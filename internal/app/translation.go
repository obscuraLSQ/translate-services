package app

import (
	"errors"
	"strings"

	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type baiduFallbackServices struct {
	nmt translation.TranslationService
	llm translation.TranslationService
}

func newBaiduFallbackChain(primary translation.TranslationService, tiers *baiduFallbackServices, withCache func(translation.TranslationService) translation.TranslationService) (*baidu.BaiduFallbackService, error) {
	nmt, err := baidu.NewBaiduNMTFallbackService(withCache(tiers.nmt), tiers.nmt, withCache(tiers.llm))
	if err != nil {
		return nil, err
	}
	return baidu.NewBaiduFallbackService(withCache(primary), primary, nmt)
}

func selectBaiduFallback(cfg *config.Config) (*baiduFallbackServices, error) {
	if cfg.Translation.BaiduFallbackEnabled {
		if !strings.EqualFold(cfg.Translation.ServiceType, string(ServiceTypeBaidu)) {
			return nil, errors.New("百度降级仅支持 service_type=baidu")
		}
		modelConfig := baidu.LLMConfig{
			AppID:     cfg.Translation.BaiduLLM.AppID,
			APIKey:    cfg.Translation.BaiduLLM.APIKey,
			BaseURL:   cfg.Translation.BaiduLLM.BaseURL,
			ModelType: "nmt",
			Reference: cfg.Translation.BaiduLLM.Reference,
		}
		nmt, err := baidu.NewBaiduLLMTranslator(modelConfig)
		if err != nil {
			return nil, err
		}
		modelConfig.ModelType = "llm"
		llm, err := baidu.NewBaiduLLMTranslator(modelConfig)
		if err != nil {
			return nil, err
		}
		return &baiduFallbackServices{nmt: nmt, llm: llm}, nil
	}
	return nil, nil
}

// selectTranslationService maps runtime settings to provider-owned configuration.
func selectTranslationService(cfg *config.Config) (translation.TranslationService, error) {
	factory := NewFactory()
	serviceType := cfg.Translation.ServiceType
	if strings.TrimSpace(serviceType) == "" {
		serviceType = string(ServiceTypeDeepLX)
	}
	service, err := factory.CreateService(
		ServiceType(strings.ToLower(serviceType)),
		&TranslationServiceConfig{
			APIKey:  cfg.Translation.APIKey,
			BaseURL: cfg.Translation.BaseURL,
			Timeout: cfg.Translation.Timeout,
			Baidu: baidu.Config{
				AppID: cfg.Translation.Baidu.AppID, AppKey: cfg.Translation.Baidu.AppKey,
				NeedIntervene: cfg.Translation.Baidu.NeedIntervene,
			},
			BaiduLLM: baidu.LLMConfig{
				AppID:     cfg.Translation.BaiduLLM.AppID,
				APIKey:    cfg.Translation.BaiduLLM.APIKey,
				BaseURL:   cfg.Translation.BaiduLLM.BaseURL,
				ModelType: cfg.Translation.BaiduLLM.ModelType,
				Reference: cfg.Translation.BaiduLLM.Reference},
		},
	)
	if err != nil {
		return nil, err
	}
	return service, nil
}
