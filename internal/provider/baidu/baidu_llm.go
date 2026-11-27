package baidu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/obscuraLSQ/translate-services/internal/httpclient"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// BaiduLLMTranslator 调用百度大模型文本翻译接口。该适配器与 BaiduTranslator 完全独立。
type BaiduLLMTranslator struct {
	config LLMConfig
	client *http.Client
	baiduRuntime
}

func NewBaiduLLMTranslator(config LLMConfig) (*BaiduLLMTranslator, error) {
	if strings.TrimSpace(config.AppID) == "" {
		return nil, errors.New("百度大模型翻译 AppID 不能为空")
	}
	if strings.TrimSpace(config.APIKey) == "" {
		return nil, errors.New("百度大模型翻译 API Key 不能为空")
	}
	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, errors.New("百度大模型翻译 URL 不能为空")
	}
	return &BaiduLLMTranslator{config: config, client: httpclient.New(defaultBaiduClientTimeout), baiduRuntime: newBaiduRuntime()}, nil
}

func (b *BaiduLLMTranslator) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return b.TranslateWithModel(ctx, q, sl, tl, dt, b.config.ModelType)
}

func (b *BaiduLLMTranslator) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*translation.Response, error) {
	result, err := b.TranslateText(ctx, q, sl, tl, model)
	if err != nil {
		return nil, err
	}
	return buildBaiduResponse(result, dt), nil
}

func (b *BaiduLLMTranslator) TranslateText(ctx context.Context, q, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sl = baiduSourceLanguage(sl)
	q = cleanBaiduText(q)
	if len([]rune(q)) > MaxQueryChars {
		return nil, fmt.Errorf("百度翻译文本超过 %d 字符限制", MaxQueryChars)
	}
	if len([]byte(q)) > MaxQueryBytes {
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
		select {
		case <-flight.done:
			result := flight.result
			if result.err != nil {
				metrics.ObserveShared(b.MetricsService(model), "provider")
				return nil, result.err
			}
			if baiduSourceMatches(result.response, sl) {
				metrics.ObserveShared(b.MetricsService(model), "provider")
				return translation.CloneBatchResult(result.response), nil
			}
			// 源语言不匹配时放弃共享结果，直接调用百度大模型接口。
			return b.translateDirect(ctx, q, sl, tl, model)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	response, err := b.translateDirect(ctx, q, sl, tl, model)
	b.finishFlight(q, tl, flight, response, err)
	if err != nil {
		return nil, err
	}
	return translation.CloneBatchResult(response), nil
}

func (b *BaiduLLMTranslator) translateDirect(ctx context.Context, q, sl, tl, model string) (response *translation.BatchResult, err error) {
	started := time.Now()
	observation := metrics.NewUpstreamCall(b.MetricsService(model), utf8.RuneCountInString(q))
	defer func() {
		observation.Finish(err)
		count := 0
		if response != nil {
			count = len(response.Segments)
		}
		logging.UpstreamResult(ctx, "BaiduLLM", model, utf8.RuneCountInString(q), count, started, err)
	}()
	params := newBaiduTranslationParams(q, sl, tl)
	payload := map[string]string{"appid": b.config.AppID, "q": params.Q, "from": params.From, "to": params.To}
	if model = strings.TrimSpace(model); model == "" {
		model = strings.TrimSpace(b.config.ModelType)
	}
	if model != "" {
		payload["model_type"] = model
	}
	if b.config.Reference != "" {
		payload["reference"] = b.config.Reference
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("编码百度大模型翻译请求失败: %w", err)
	}
	data, err := b.doRequest(ctx, b.client, http.MethodPost, b.config.BaseURL, body, "application/json", map[string]string{
		"Authorization": "Bearer " + b.config.APIKey,
	}, observation)
	if err != nil {
		return nil, fmt.Errorf("请求百度大模型翻译失败: %w", err)
	}
	result, err := parseBaiduResponse(data)
	if err != nil {
		return nil, fmt.Errorf("解析百度大模型翻译响应失败: %w", err)
	}
	return buildBaiduResult(result, sl), nil
}
func (b *BaiduLLMTranslator) GetName() string { return "BaiduLLM" }

func (*BaiduLLMTranslator) NormalizeSingleResponse(response *translation.Response, original string) (*translation.Response, error) {
	return translation.NormalizeSingleResponse(response, original)
}
func (b *BaiduLLMTranslator) IsAvailable() bool {
	return strings.TrimSpace(b.config.AppID) != "" && strings.TrimSpace(b.config.APIKey) != "" && strings.TrimSpace(b.config.BaseURL) != ""
}

func (b *BaiduLLMTranslator) CacheKeyVariants(q, sl, tl, model string) []translation.CacheKeyVariant {
	if strings.TrimSpace(model) == "" {
		model = strings.TrimSpace(b.config.ModelType)
	}
	return []translation.CacheKeyVariant{{Text: cleanBaiduText(q), SourceLang: baiduSourceLanguage(sl), TargetLang: tl, Model: model}}
}
