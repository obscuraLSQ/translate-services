package translator

import "github.com/obscuraLSQ/translate-services/internal/provider/baidu"

// TranslationServiceConfig is the factory input; providers own their adapter configuration.
// Existing fields remain unchanged during migration.
type TranslationServiceConfig struct {
	APIKey   string
	BaseURL  string
	Timeout  int
	Baidu    baidu.Config
	BaiduLLM baidu.LLMConfig
}

// Temporary compatibility aliases. New provider callers use their own package.
type BaiduConfig = baidu.Config
type BaiduLLMConfig = baidu.LLMConfig
