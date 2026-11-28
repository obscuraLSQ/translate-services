package app

import "github.com/obscuraLSQ/translate-services/internal/provider/baidu"

// TranslationServiceConfig groups provider-owned construction settings.
type TranslationServiceConfig struct {
	Baidu    baidu.Config
	BaiduLLM baidu.LLMConfig
}
