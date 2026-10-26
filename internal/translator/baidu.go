package translator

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

	"github.com/XgzK/translate-services/internal/langutil"
	"github.com/XgzK/translate-services/internal/translation"
)

const (
	// 百度翻译开放平台默认配置
	defaultBaiduBaseURL       = "https://fanyi-api.baidu.com"
	defaultBaiduClientTimeout = 10 * time.Second
	maxBaiduQueryBytes        = 6000
	maxBaiduQueryChars        = 2000
	baiduRequestInterval      = time.Second
)

// BaiduTranslator 百度翻译开放平台服务实现。
type BaiduTranslator struct {
	config      BaiduConfig
	client      *http.Client
	baseURL     string
	requestGate chan struct{}
	nextRequest time.Time
	recent      *recentBaiduCache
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
func NewBaiduTranslator(config BaiduConfig) (*BaiduTranslator, error) {
	if strings.TrimSpace(config.AppID) == "" || strings.TrimSpace(config.AppKey) == "" {
		return nil, errors.New("百度翻译需要 app id 和 app key")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaiduBaseURL
	}
	return &BaiduTranslator{
		config:      config,
		client:      defaultHTTPClient(defaultBaiduClientTimeout),
		baseURL:     baseURL,
		requestGate: make(chan struct{}, 1),
		recent:      newRecentBaiduCache(),
	}, nil
}

// Translate 执行百度翻译，参数: 上下文、文本、源语言、目标语言、数据类型，返回: 翻译响应或错误
func (b *BaiduTranslator) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

// TranslateWithModel 执行百度翻译，百度接口暂不使用模型参数。
func (b *BaiduTranslator) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, _ string) (*translation.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	q = cleanBaiduText(q)
	if utf8.RuneCountInString(q) > maxBaiduQueryChars {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字符限制", maxBaiduQueryChars)
	}
	if len(q) > maxBaiduQueryBytes {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字节限制", maxBaiduQueryBytes)
	}
	if strings.TrimSpace(q) == "" {
		return nil, errors.New("翻译文本不能为空")
	}
	if strings.TrimSpace(tl) == "" {
		return nil, errors.New("目标语言不能为空")
	}

	flight, owner := b.recent.beginFlight(q, sl, tl)
	if !owner {
		var result baiduTranslationResult
		select {
		case result = <-flight.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if result.err != nil {
			return nil, result.err
		}
		if baiduSourceMatches(result.response, sl) {
			return cloneTranslationResponse(result.response), nil
		}
		// 不匹配：放弃共享结果，直接调百度，不再经过 beginFlight
		return b.translateDirect(ctx, q, sl, tl, dt)
	}

	response, err := b.translateDirect(ctx, q, sl, tl, dt)
	b.recent.finishFlight(q, tl, flight, response, err)
	if err != nil {
		return nil, err
	}
	return cloneTranslationResponse(response), nil
}

// translateDirect 直接调百度并构造 response，不参与 singleflight。
func (b *BaiduTranslator) translateDirect(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	data, err := b.translate(ctx, q, sl, tl)
	if err != nil {
		return nil, err
	}
	result, err := parseBaiduResponse(data)
	if err != nil {
		return nil, fmt.Errorf("解析百度翻译响应失败: %w", err)
	}
	source := normalizeBaiduSource(result.From)
	if source == "" {
		source = normalizeBaiduSource(baiduLanguage(sl))
	}
	response := &translation.Response{
		Src: source,
		LDResult: &translation.LanguageDetectionResult{
			Srclangs:            []string{source},
			SrclangsConfidences: []float64{0.99},
		},
	}
	if langutil.Includes(dt, "t") || len(dt) == 0 {
		for _, sentence := range result.TransResult {
			response.Sentences = append(response.Sentences, translation.Sentence{Orig: sentence.Src, Trans: sentence.Dst, Backend: 1})
		}
	}
	return response, nil
}

func baiduSourceMatches(response *translation.Response, requested string) bool {
	requested = baiduLanguage(requested)
	return requested == "auto" || (response != nil && baiduLanguage(response.Src) == requested)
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
		return nil, fmt.Errorf("百度翻译失败 (%d): %s", failure.ErrorCode, failure.ErrorMsg)
	}

	var success baiduSuccessResponse
	if err := json.Unmarshal(data, &success); err != nil {
		return nil, err
	}
	return &success, nil
}

// translate 调用百度开放平台通用文本翻译接口。
func (b *BaiduTranslator) translate(ctx context.Context, q, sl, tl string) ([]byte, error) {
	// 串行发送并控制请求间隔，等待期间允许上下文取消。
	select {
	case b.requestGate <- struct{}{}:
		defer func() { <-b.requestGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	timer := time.NewTimer(time.Until(b.nextRequest))
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	salt := strconv.FormatInt(time.Now().UnixNano(), 10)
	values := url.Values{
		"q":     {q},
		"from":  {baiduLanguage(sl)},
		"to":    {baiduLanguage(tl)},
		"appid": {b.config.AppID},
		"salt":  {salt},
		"sign":  {baiduSign(b.config.AppID, q, salt, b.config.AppKey)},
	}
	if b.config.NeedIntervene {
		values.Set("needIntervene", "1")
	}

	endpoint := b.baseURL + "/api/trans/vip/translate"
	b.nextRequest = time.Now().Add(baiduRequestInterval)
	statusCode, data, err := doHTTPWithContentType(ctx, b.client, http.MethodPost, endpoint, []byte(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return nil, fmt.Errorf("请求百度翻译失败: %w", err)
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("百度翻译返回 HTTP %d: %s", statusCode, strings.TrimSpace(string(data)))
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
