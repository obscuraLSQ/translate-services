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

	"github.com/XgzK/translate-services/internal/langutil"
	"github.com/XgzK/translate-services/internal/translation"
)

const (
	// 百度翻译开放平台默认配置
	defaultBaiduBaseURL       = "https://fanyi-api.baidu.com"
	defaultBaiduClientTimeout = 10 * time.Second
	maxBaiduQueryBytes        = 6000
)

// BaiduTranslator 百度翻译开放平台服务实现。
type BaiduTranslator struct {
	config  BaiduConfig
	client  *http.Client
	baseURL string
}

// baiduTranslateResponse 百度翻译响应结构，参数: 无，返回: 无
type baiduTranslateResponse struct {
	From        string `json:"from"`
	To          string `json:"to"`
	TransResult []struct {
		Src string `json:"src"`
		Dst string `json:"dst"`
	} `json:"trans_result"`
	ErrorCode int    `json:"error_code"`
	ErrorMsg  string `json:"error_msg"`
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
		config:  config,
		client:  defaultHTTPClient(defaultBaiduClientTimeout),
		baseURL: baseURL,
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
	if len([]byte(q)) > maxBaiduQueryBytes {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字节限制", maxBaiduQueryBytes)
	}
	if strings.TrimSpace(q) == "" {
		return nil, errors.New("翻译文本不能为空")
	}
	if strings.TrimSpace(tl) == "" {
		return nil, errors.New("目标语言不能为空")
	}

	data, err := b.translate(ctx, q, sl, tl)
	if err != nil {
		return nil, err
	}

	var result baiduTranslateResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("解析百度翻译响应失败: %w", err)
	}
	if result.ErrorCode != 0 {
		return nil, fmt.Errorf("百度翻译失败 (%d): %s", result.ErrorCode, result.ErrorMsg)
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

// translate 调用百度开放平台通用文本翻译接口。
func (b *BaiduTranslator) translate(ctx context.Context, q, sl, tl string) ([]byte, error) {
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
