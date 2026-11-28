package app

import (
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"reflect"
	"testing"
)

func TestFactoryCreatesOnlySupportedProviders(t *testing.T) {
	factory := NewFactory()
	cfg := &TranslationServiceConfig{
		Baidu:    baidu.Config{AppID: "app", AppKey: "key"},
		BaiduLLM: baidu.LLMConfig{AppID: "app", APIKey: "key", BaseURL: "https://example.test", ModelType: "nmt"},
	}
	for kind, name := range map[ServiceType]string{ServiceTypeBaidu: "Baidu", ServiceTypeBaiduLLM: "BaiduLLM"} {
		provider, err := factory.CreateService(kind, cfg)
		if err != nil || provider == nil || !provider.IsAvailable() || provider.GetName() != name {
			t.Fatalf("kind=%s provider=%v err=%v", kind, provider, err)
		}
		if factory.GetServiceInfo(kind) == "" {
			t.Fatal("missing provider info")
		}
	}
	if got := factory.GetSupportedServices(); !reflect.DeepEqual(got, []ServiceType{ServiceTypeBaidu, ServiceTypeBaiduLLM}) {
		t.Fatalf("supported=%v", got)
	}
	for _, kind := range []ServiceType{"deeplx", "google", "custom", "unknown"} {
		if p, err := factory.CreateService(kind, cfg); err == nil || p != nil {
			t.Fatalf("unsupported %s provider=%v err=%v", kind, p, err)
		}
	}
	for _, kind := range []ServiceType{ServiceTypeBaidu, ServiceTypeBaiduLLM} {
		for _, invalid := range []*TranslationServiceConfig{nil, {}} {
			if p, err := factory.CreateService(kind, invalid); err == nil || p != nil {
				t.Fatalf("invalid config provider=%v err=%v", p, err)
			}
		}
	}
}
