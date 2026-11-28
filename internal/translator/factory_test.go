package translator

import "testing"

func TestFactoryCompatibility(t *testing.T) {
	service, err := NewFactory().CreateService(ServiceTypeBaidu, &TranslationServiceConfig{Baidu: BaiduConfig{AppID: "app", AppKey: "key"}})
	if err != nil || service == nil || service.GetName() != "Baidu" {
		t.Fatalf("service=%v err=%v", service, err)
	}
}
