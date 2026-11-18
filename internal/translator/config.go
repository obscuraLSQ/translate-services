package translator

import (
	"github.com/obscuraLSQ/translate-services/internal/app"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
)

// Temporary compatibility aliases.
type TranslationServiceConfig = app.TranslationServiceConfig
type BaiduConfig = baidu.Config
type BaiduLLMConfig = baidu.LLMConfig
