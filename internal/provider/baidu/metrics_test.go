package baidu

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/metrics"
)

func requireCircuitMetric(t *testing.T, name string, want float64) {
	t.Helper()
	w := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	line := fmt.Sprintf("translation_%s{service=\"test\"} %g\n", name, want)
	if !strings.Contains(w.Body.String(), line) {
		t.Fatalf("missing metric %s", line)
	}
}

func TestMetricsServiceUsesResolvedModelWithoutExposingOverrides(t *testing.T) {
	for _, test := range []struct{ configured, requested, want string }{
		{"nmt", "", "baidu_nmt"},
		{"nmt", "llm", "baidu_llm"},
		{"llm", " nmt ", "baidu_nmt"},
		{"", "", "baidu_model_default"},
		{"llm", "user-defined-private-model", "baidu_model_other"},
	} {
		provider := &BaiduLLMTranslator{config: LLMConfig{ModelType: test.configured}}
		if got := metrics.ServiceName(provider, test.requested); got != test.want {
			t.Errorf("configured=%q requested=%q service=%q want=%q", test.configured, test.requested, got, test.want)
		}
	}
}
