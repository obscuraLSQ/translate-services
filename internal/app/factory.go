package app

import (
	"fmt"
	"strings"

	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type ServiceType string

const (
	ServiceTypeBaidu    ServiceType = "baidu"
	ServiceTypeBaiduLLM ServiceType = "baidu_llm"
)

// TranslationServiceFactory creates providers; app owns cache/fallback composition.
type TranslationServiceFactory struct{}

func NewFactory() *TranslationServiceFactory { return &TranslationServiceFactory{} }

func (*TranslationServiceFactory) CreateService(serviceType ServiceType, cfg *TranslationServiceConfig) (translation.TranslationService, error) {
	if cfg == nil {
		return nil, fmt.Errorf("翻译服务配置不能为空")
	}
	switch strings.ToLower(strings.TrimSpace(string(serviceType))) {
	case string(ServiceTypeBaidu):
		provider, err := baidu.NewBaiduTranslator(cfg.Baidu)
		if err != nil {
			return nil, err
		}
		return provider, nil
	case string(ServiceTypeBaiduLLM):
		provider, err := baidu.NewBaiduLLMTranslator(cfg.BaiduLLM)
		if err != nil {
			return nil, err
		}
		return provider, nil
	default:
		return nil, fmt.Errorf("不支持的翻译服务类型: %s", serviceType)
	}
}

func (*TranslationServiceFactory) GetSupportedServices() []ServiceType {
	return []ServiceType{ServiceTypeBaidu, ServiceTypeBaiduLLM}
}

func (*TranslationServiceFactory) GetServiceInfo(serviceType ServiceType) string {
	switch serviceType {
	case ServiceTypeBaidu:
		return "百度通用文本翻译"
	case ServiceTypeBaiduLLM:
		return "百度模型翻译（nmt / llm）"
	default:
		return "不支持的翻译服务"
	}
}
