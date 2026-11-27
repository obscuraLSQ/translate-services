package baidu

import "strings"

// Metric identities describe the actual API tier, not a cache/fallback wrapper.
// Unknown model overrides share one bounded label instead of exposing raw input.
func (*BaiduTranslator) MetricsService(string) string { return "baidu_text" }

func (b *BaiduLLMTranslator) MetricsService(model string) string {
	if model = strings.TrimSpace(model); model == "" {
		model = strings.TrimSpace(b.config.ModelType)
	}
	switch model {
	case "nmt":
		return "baidu_nmt"
	case "llm":
		return "baidu_llm"
	case "":
		return "baidu_model_default"
	default:
		return "baidu_model_other"
	}
}
