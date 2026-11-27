package baidu

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obscuraLSQ/translate-services/internal/httpclient"
	"github.com/obscuraLSQ/translate-services/internal/langutil"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

const (
	// 百度翻译开放平台默认配置
	defaultBaiduBaseURL       = "https://fanyi-api.baidu.com"
	defaultBaiduClientTimeout = 10 * time.Second
	MaxQueryBytes             = 6000
	MaxQueryChars             = 2000
	baiduRequestInterval      = 100 * time.Millisecond
)

// BaiduTranslator 百度翻译开放平台服务实现。
type BaiduTranslator struct {
	config  Config
	client  *http.Client
	baseURL string
	baiduRuntime
}

// baiduSuccessResponse 百度翻译成功响应结构，参数: 无，返回: 无
type baiduSuccessResponse struct {
	From        string `json:"from"`
	To          string `json:"to"`
	TransResult []struct {
		Src string `json:"src"`
		Dst string `json:"dst"`
	} `json:"trans_result"`
}

// baiduErrorResponse 百度翻译失败响应结构，参数: 无，返回: 无
type baiduErrorResponse struct {
	ErrorCode baiduErrorCode `json:"error_code"`
	ErrorMsg  string         `json:"error_msg"`
}

// baiduErrorCode 兼容百度接口将错误码返回为数字或数字字符串的情况。
type baiduErrorCode int

// 单条调用仍将无效结果作为错误返回；批量调用将其识别为无法回填的结果。
var errInvalidBaiduResult = errors.New("invalid Baidu translation result")

const (
	BaiduCodeSuccess        = 52000
	BaiduCodeQuotaExhausted = 54004
)

// BaiduAPIError 保留百度返回的业务错误码，供上层按类型判断。
type BaiduAPIError struct {
	Code    int
	Message string
}

func (e *BaiduAPIError) LogErrorCode() int { return e.Code }

func (e *BaiduAPIError) Error() string {
	return fmt.Sprintf("百度翻译失败 (%d): %s", e.Code, e.Message)
}

// IsBaiduQuotaExhausted 识别通用文本和大模型翻译共同使用的额度错误码。
func IsBaiduQuotaExhausted(err error) bool {
	var apiErr *BaiduAPIError
	return errors.As(err, &apiErr) && apiErr.Code == BaiduCodeQuotaExhausted
}

// UnmarshalJSON 解析百度错误码，参数: JSON 数据，返回: 解析错误。
func (c *baiduErrorCode) UnmarshalJSON(data []byte) error {
	if string(data) == "null" || len(data) == 0 {
		*c = 0
		return nil
	}

	var code string
	if data[0] == '"' {
		if err := json.Unmarshal(data, &code); err != nil {
			return err
		}
	} else {
		code = string(data)
	}

	value, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil {
		return fmt.Errorf("百度错误码格式无效: %s", string(data))
	}
	*c = baiduErrorCode(value)
	return nil
}

// NewBaiduTranslator 创建百度翻译服务，参数: 百度配置，返回: 百度翻译器或错误
func NewBaiduTranslator(config Config) (*BaiduTranslator, error) {
	if strings.TrimSpace(config.AppID) == "" || strings.TrimSpace(config.AppKey) == "" {
		return nil, errors.New("百度翻译需要 app id 和 app key")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaiduBaseURL
	}
	return &BaiduTranslator{
		config:       config,
		client:       httpclient.New(defaultBaiduClientTimeout),
		baseURL:      baseURL,
		baiduRuntime: newBaiduRuntime(),
	}, nil
}

// Translate 执行百度翻译，参数: 上下文、文本、源语言、目标语言、数据类型，返回: 翻译响应或错误
func (b *BaiduTranslator) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

// TranslateWithModel 执行百度翻译，百度接口暂不使用模型参数。
func (b *BaiduTranslator) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*translation.Response, error) {
	result, err := b.TranslateText(ctx, q, sl, tl, model)
	if err != nil {
		return nil, err
	}
	return buildBaiduResponse(result, dt), nil
}

func (b *BaiduTranslator) TranslateText(ctx context.Context, q, sl, tl, _ string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sl = baiduSourceLanguage(sl)
	q = cleanBaiduText(q)
	if utf8.RuneCountInString(q) > MaxQueryChars {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字符限制", MaxQueryChars)
	}
	if len(q) > MaxQueryBytes {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字节限制", MaxQueryBytes)
	}
	if strings.TrimSpace(q) == "" {
		return nil, errors.New("翻译文本不能为空")
	}
	if strings.TrimSpace(tl) == "" {
		return nil, errors.New("目标语言不能为空")
	}

	flight, owner := b.beginFlight(q, sl, tl)
	if !owner {
		var result baiduTranslationResult
		select {
		case <-flight.done:
			result = flight.result
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if result.err != nil {
			metrics.ObserveShared(b.MetricsService(""), "provider")
			return nil, result.err
		}
		if baiduSourceMatches(result.response, sl) {
			metrics.ObserveShared(b.MetricsService(""), "provider")
			return translation.CloneBatchResult(result.response), nil
		}
		// 不匹配：放弃共享结果，直接调百度，不再经过 beginFlight
		return b.translateDirect(ctx, q, sl, tl)
	}

	response, err := b.translateDirect(ctx, q, sl, tl)
	b.finishFlight(q, tl, flight, response, err)
	if err != nil {
		return nil, err
	}
	return translation.CloneBatchResult(response), nil
}

// translateDirect 直接调百度并构造 response，不参与 singleflight。
func (b *BaiduTranslator) translateDirect(ctx context.Context, q, sl, tl string) (response *translation.BatchResult, err error) {
	started := time.Now()
	observation := metrics.NewUpstreamCall(b.MetricsService(""), utf8.RuneCountInString(q))
	defer func() {
		observation.Finish(err)
		count := 0
		if response != nil {
			count = len(response.Segments)
		}
		logging.UpstreamResult(ctx, "Baidu", "", utf8.RuneCountInString(q), count, started, err)
	}()
	data, err := b.translate(ctx, q, sl, tl, observation)
	if err != nil {
		return nil, err
	}
	result, err := parseBaiduResponse(data)
	if err != nil {
		return nil, fmt.Errorf("解析百度翻译响应失败: %w", err)
	}
	return buildBaiduResult(result, sl), nil
}

// buildBaiduResult maps provider segments directly into protocol-independent results.
func buildBaiduResult(result *baiduSuccessResponse, requestedSource string) *translation.BatchResult {
	source := normalizeBaiduSource(result.From)
	if source == "" {
		source = normalizeBaiduSource(baiduLanguage(requestedSource))
	}
	response := &translation.BatchResult{SourceLang: source, Segments: make([]translation.Segment, len(result.TransResult))}
	for i, segment := range result.TransResult {
		response.Segments[i] = translation.Segment{Original: segment.Src, Text: segment.Dst}
	}
	return response
}

// buildBaiduResponse is used only by the Google-compatible single-text API.
func buildBaiduResponse(result *translation.BatchResult, dt []string) *translation.Response {
	response := &translation.Response{Src: result.SourceLang, LDResult: &translation.LanguageDetectionResult{
		Srclangs: []string{result.SourceLang}, SrclangsConfidences: []float64{0.99},
	}}
	if langutil.Includes(dt, "t") || len(dt) == 0 {
		for _, segment := range result.Segments {
			response.Sentences = append(response.Sentences, translation.Sentence{Orig: segment.Original, Trans: segment.Text, Backend: 1})
		}
	}
	return response
}

func baiduSourceMatches(response *translation.BatchResult, requested string) bool {
	requested = baiduLanguage(requested)
	return requested == "auto" || (response != nil && baiduLanguage(response.SourceLang) == requested)
}

// parseBaiduResponse 按百度响应类型解析成功或失败结果。
func parseBaiduResponse(data []byte) (*baiduSuccessResponse, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}

	if rawCode, ok := fields["error_code"]; ok {
		var failure baiduErrorResponse
		if err := json.Unmarshal(rawCode, &failure.ErrorCode); err != nil {
			return nil, err
		}
		if rawMessage, ok := fields["error_msg"]; ok {
			if err := json.Unmarshal(rawMessage, &failure.ErrorMsg); err != nil {
				return nil, err
			}
		}
		if int(failure.ErrorCode) != BaiduCodeSuccess {
			return nil, &BaiduAPIError{Code: int(failure.ErrorCode), Message: failure.ErrorMsg}
		}
	}

	var success baiduSuccessResponse
	if err := json.Unmarshal(data, &success); err != nil {
		return nil, err
	}
	if len(success.TransResult) == 0 {
		return nil, fmt.Errorf("%w: 百度翻译成功响应缺少有效 trans_result", errInvalidBaiduResult)
	}
	for _, sentence := range success.TransResult {
		if strings.TrimSpace(sentence.Dst) == "" {
			return nil, fmt.Errorf("%w: 百度翻译成功响应包含空译文", errInvalidBaiduResult)
		}
	}
	return &success, nil
}

// translate 调用百度开放平台通用文本翻译接口。
func (b *BaiduTranslator) translate(ctx context.Context, q, sl, tl string, observation *metrics.UpstreamCall) ([]byte, error) {
	salt := strconv.FormatInt(time.Now().UnixNano(), 10)
	params := newBaiduTranslationParams(q, sl, tl)
	values := url.Values{
		"q":     {params.Q},
		"from":  {params.From},
		"to":    {params.To},
		"appid": {b.config.AppID},
		"salt":  {salt},
		"sign":  {baiduSign(b.config.AppID, params.Q, salt, b.config.AppKey)},
	}
	if b.config.NeedIntervene {
		values.Set("needIntervene", "1")
	}

	endpoint := b.baseURL + "/api/trans/vip/translate"
	data, err := b.doRequest(ctx, b.client, http.MethodPost, endpoint, []byte(values.Encode()), "application/x-www-form-urlencoded", nil, observation)
	if err != nil {
		return nil, fmt.Errorf("请求百度翻译失败: %w", err)
	}
	return data, nil
}

// baiduSign 生成百度翻译开放平台签名。
func baiduSign(appID, query, salt, appKey string) string {
	hash := md5.Sum([]byte(appID + query + salt + appKey))
	return hex.EncodeToString(hash[:])
}

// GetName 返回服务名称，参数: 无，返回: 服务名称
func (b *BaiduTranslator) GetName() string { return "Baidu" }

func (*BaiduTranslator) NormalizeSingleResponse(response *translation.Response, original string) (*translation.Response, error) {
	return translation.NormalizeSingleResponse(response, original)
}

// IsAvailable 检查百度配置是否可用，参数: 无，返回: 配置是否可用
func (b *BaiduTranslator) IsAvailable() bool {
	return strings.TrimSpace(b.config.AppID) != "" && strings.TrimSpace(b.config.AppKey) != ""
}

// baiduLanguage 转换为百度语言代码，参数: 标准语言代码，返回: 百度语言代码
func baiduLanguage(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "", "auto":
		return "auto"
	case "zh-cn", "zh-hans", "zh":
		return "zh"
	case "zh-tw", "zh-hant":
		return "cht"
	case "en-us", "en-gb":
		return "en"
	case "ja":
		return "jp"
	case "ko":
		return "kor"
	case "nb", "no", "nn":
		// Google/BCP-47 的挪威语代码映射为百度支持的 Norwegian 代码。
		return "nor"
	default:
		return strings.ToLower(strings.TrimSpace(code))
	}
}

// normalizeBaiduSource 转换百度返回的源语言代码，参数: 百度语言代码，返回: 标准语言代码
func normalizeBaiduSource(code string) string {
	switch code {
	case "zh":
		return "zh-CN"
	case "cht":
		return "zh-TW"
	case "jp":
		return "ja"
	case "kor":
		return "ko"
	default:
		return code
	}
}
