package app

import "github.com/obscuraLSQ/translate-services/internal/provider/baidu"

// TranslationServiceConfig configures provider construction; provider packages own adapter settings.
type TranslationServiceConfig struct {
	APIKey   string
	BaseURL  string
	Timeout  int
	Baidu    baidu.Config
	BaiduLLM baidu.LLMConfig
}
