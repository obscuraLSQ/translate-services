package translator

import (
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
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
