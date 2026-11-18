package translator

import "testing"

func TestFactoryCompatibility(t *testing.T) {
	service, err := NewFactory().CreateServiceSimple(ServiceTypeDeepLX, "sk-test-key")
	if err != nil || service == nil || service.GetName() != "DeepLX" {
		t.Fatalf("service=%v err=%v", service, err)
	}
}
