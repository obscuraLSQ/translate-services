package translator

import (
	"net/http"

	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/provider/deeplx"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// Temporary compatibility entry points. Provider implementations live in internal/provider.
type BaiduTranslator = baidu.BaiduTranslator
type BaiduLLMTranslator = baidu.BaiduLLMTranslator
type BaiduFallbackService = baidu.BaiduFallbackService
type BaiduAPIError = baidu.BaiduAPIError

const (
	BaiduCodeSuccess        = baidu.BaiduCodeSuccess
	BaiduCodeQuotaExhausted = baidu.BaiduCodeQuotaExhausted
)

func NewBaiduTranslator(config BaiduConfig) (*BaiduTranslator, error) {
	return baidu.NewBaiduTranslator(config)
}

func NewBaiduLLMTranslator(config BaiduLLMConfig) (*BaiduLLMTranslator, error) {
	return baidu.NewBaiduLLMTranslator(config)
}

func NewBaiduFallbackService(primary, probe, fallback translation.TranslationService) (*BaiduFallbackService, error) {
	return baidu.NewBaiduFallbackService(primary, probe, fallback)
}

func NewBaiduNMTFallbackService(nmt, probe, llm translation.TranslationService) (*BaiduFallbackService, error) {
	return baidu.NewBaiduNMTFallbackService(nmt, probe, llm)
}

func IsBaiduQuotaExhausted(err error) bool { return baidu.IsBaiduQuotaExhausted(err) }

type DeepLXTranslator = deeplx.DeepLXTranslator
type GoogleTranslator = deeplx.GoogleTranslator
type TranslationRequest = deeplx.TranslationRequest
type TranslationResponse = deeplx.TranslationResponse
type TranslationResult = deeplx.TranslationResult
type Translator = deeplx.Translator

func NewTranslator(apiKey string) (*DeepLXTranslator, error) {
	return deeplx.NewTranslator(apiKey)
}

func NewTranslatorWithConfig(config *TranslationServiceConfig) (*DeepLXTranslator, error) {
	return deeplx.NewTranslatorWithConfig(deepLXConfig(config))
}

func NewTranslatorWithClient(apiKey string, client *http.Client) (*DeepLXTranslator, error) {
	return deeplx.NewTranslatorWithClient(apiKey, client)
}

func NewGoogleTranslator(apiKey string) (*GoogleTranslator, error) {
	return deeplx.NewGoogleTranslator(apiKey)
}

func NewGoogleTranslatorWithConfig(config *TranslationServiceConfig) (*GoogleTranslator, error) {
	return deeplx.NewGoogleTranslatorWithConfig(deepLXConfig(config))
}

func NewGoogleTranslatorWithClient(apiKey string, client interface{}) (*GoogleTranslator, error) {
	return deeplx.NewGoogleTranslatorWithClient(apiKey, client)
}

func deepLXConfig(config *TranslationServiceConfig) *deeplx.Config {
	if config == nil {
		return nil
	}
	return &deeplx.Config{APIKey: config.APIKey, BaseURL: config.BaseURL, Timeout: config.Timeout}
}
