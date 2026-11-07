package server

import (
	"testing"

	"github.com/XgzK/translate-services/internal/config"
	"github.com/XgzK/translate-services/internal/translator"
)

func TestSelectBaiduFallbackOnlyForGeneralTranslation(t *testing.T) {
	cfg := &config.Config{Translation: config.TranslationConfig{
		ServiceType:          "baidu",
		BaiduFallbackEnabled: true,
		Baidu:                config.BaiduConfig{AppID: "app", AppKey: "key"},
		BaiduLLM: config.BaiduLLMConfig{
			AppID: "app", APIKey: "key", BaseURL: "https://example.test",
		},
	}}
	service, err := selectBaiduFallback(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := service.(*translator.BaiduLLMTranslator); !ok {
		t.Fatalf("fallback service = %T, want *BaiduLLMTranslator", service)
	}

	cfg.Translation.ServiceType = "baidu_llm"
	cfg.Translation.BaiduFallbackEnabled = false
	service, err = selectBaiduFallback(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if service != nil {
		t.Fatalf("direct LLM should not use fallback: %T", service)
	}
}
