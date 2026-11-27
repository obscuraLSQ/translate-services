package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/app"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
)

func scrapeMetrics(t *testing.T, s *Server, token string) string {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("metrics status=%d", w.Code)
	}
	return w.Body.String()
}

func metricValue(t *testing.T, body, series string) float64 {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if value, ok := strings.CutPrefix(line, series+" "); ok {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	}
	return 0
}

func TestHTTPMetricsCoverRejectedRequestsAndExcludeScrapes(t *testing.T) {
	cfg := &config.Config{Server: config.ServerConfig{AccessToken: "metrics-test-token", MaxBodyBytes: 64}}
	s := newBatchTestServer(t, cfg, &batchTestProvider{name: "test"})
	// Construction must be repeatable without swapping the Prometheus defaults.
	_ = newBatchTestServer(t, cfg, &batchTestProvider{name: "test"})
	before := scrapeMetrics(t, s, cfg.Server.AccessToken)
	if w := requestBatch(t, s, batchRequest{Texts: []string{"one"}, To: "zh"}, ""); w.Code != 401 {
		t.Fatalf("unauthorized status=%d", w.Code)
	}
	if w := requestBatch(t, s, batchRequest{Texts: []string{strings.Repeat("x", 100)}, To: "zh"}, cfg.Server.AccessToken); w.Code != 413 {
		t.Fatalf("large request status=%d", w.Code)
	}
	s.echo.GET("/metrics-test-panic", func(echo.Context) error { panic("private-text") })
	r := httptest.NewRequest(http.MethodGet, "/metrics-test-panic", nil)
	r.Header.Set("Authorization", "Bearer "+cfg.Server.AccessToken)
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("panic status=%d", w.Code)
	}
	unknown := httptest.NewRequest("SECRET_METHOD", "/private-text?token=secret-value", nil)
	unknown.Header.Set("Authorization", "Bearer "+cfg.Server.AccessToken)
	s.echo.ServeHTTP(httptest.NewRecorder(), unknown)
	after := scrapeMetrics(t, s, cfg.Server.AccessToken)
	for _, series := range []string{
		`translation_http_requests_total{code="401",method="POST",route="/translate/batch"}`,
		`translation_http_requests_total{code="413",method="POST",route="/translate/batch"}`,
		`translation_http_requests_total{code="500",method="GET",route="/metrics-test-panic"}`,
		`translation_http_requests_total{code="404",method="other",route="unmatched"}`,
	} {
		if delta := metricValue(t, after, series) - metricValue(t, before, series); delta != 1 {
			t.Errorf("%s delta=%v", series, delta)
		}
	}
	for _, secret := range []string{"private-text", "secret-value", "SECRET_METHOD", "metrics-test-token", `route="/metrics"`, "deeplx_requests_total"} {
		if strings.Contains(after, secret) {
			t.Errorf("metrics included %q", secret)
		}
	}
}

func TestMetricsCountEachDeepLXRetryAttempt(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"data":"译文","source_lang":"EN"}`))
	}))
	defer upstream.Close()
	cfg := &config.Config{Translation: config.TranslationConfig{ServiceType: "deeplx", APIKey: "sk-metrics-test", BaseURL: upstream.URL}}
	services, err := app.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer services.Close()
	s := newBatchTestServer(t, cfg, services.TranslationService)
	before := scrapeMetrics(t, s, "")
	w := requestBatch(t, s, batchRequest{Texts: []string{"one", "two"}, From: "en", To: "zh"}, "")
	if w.Code != 200 || calls.Load() != 3 {
		t.Fatalf("status=%d attempts=%d", w.Code, calls.Load())
	}
	after := scrapeMetrics(t, s, "")
	for series, want := range map[string]float64{
		`translation_upstream_requests_total{outcome="error",service="deeplx"}`:   1,
		`translation_upstream_requests_total{outcome="success",service="deeplx"}`: 2,
		`translation_upstream_characters_total{service="deeplx"}`:                 9,
	} {
		if delta := metricValue(t, after, series) - metricValue(t, before, series); delta != want {
			t.Errorf("%s delta=%v want=%v", series, delta, want)
		}
	}
}

func TestMetricsIdentifyActualFallbackTiers(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/api/trans/vip/translate" {
			_, _ = w.Write([]byte(`{"error_code":"54004","error_msg":"quota"}`))
			return
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		// NMT merges two nodes: this must fail validation and advance to LLM.
		results := []map[string]string{{"src": "one two", "dst": "合并"}}
		if payload["model_type"] == "llm" {
			results = []map[string]string{{"src": "one", "dst": "一"}, {"src": "two", "dst": "二"}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"from": "en", "to": "zh", "trans_result": results})
	}))
	defer upstream.Close()
	text, err := baidu.NewBaiduTranslator(baidu.Config{AppID: "app", AppKey: "key", BaseURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	nmt, err := baidu.NewBaiduLLMTranslator(baidu.LLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: "nmt"})
	if err != nil {
		t.Fatal(err)
	}
	llm, err := baidu.NewBaiduLLMTranslator(baidu.LLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: "llm"})
	if err != nil {
		t.Fatal(err)
	}
	nmtTier, err := baidu.NewBaiduNMTFallbackService(nmt, nmt, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := baidu.NewBaiduFallbackService(text, text, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	s := newBatchTestServer(t, &config.Config{}, chain)
	before := scrapeMetrics(t, s, "")
	w := requestBatch(t, s, batchRequest{Texts: []string{"one", "two"}, From: "en", To: "zh"}, "")
	if w.Code != 200 || calls.Load() != 3 || !strings.Contains(w.Body.String(), "一") {
		t.Fatalf("status=%d calls=%d body=%s", w.Code, calls.Load(), w.Body)
	}
	after := scrapeMetrics(t, s, "")
	for series, want := range map[string]float64{
		`translation_upstream_requests_total{outcome="error",service="baidu_text"}`:  1,
		`translation_upstream_requests_total{outcome="success",service="baidu_nmt"}`: 1,
		`translation_upstream_requests_total{outcome="success",service="baidu_llm"}`: 1,
		`translation_invalid_results_total{service="baidu_nmt"}`:                     1,
		`translation_fallback_total{reason="quota_exhausted",service="baidu_text"}`:  1,
		`translation_fallback_total{reason="invalid_result",service="baidu_nmt"}`:    1,
		`translation_upstream_characters_total{service="baidu_text"}`:                7,
		`translation_upstream_characters_total{service="baidu_nmt"}`:                 7,
		`translation_upstream_characters_total{service="baidu_llm"}`:                 7,
	} {
		if delta := metricValue(t, after, series) - metricValue(t, before, series); delta != want {
			t.Errorf("%s delta=%v want=%v", series, delta, want)
		}
	}
	if metricValue(t, after, `translation_quota_circuit_open{service="baidu_text"}`) != 1 || metricValue(t, after, `translation_quota_circuit_open{service="baidu_nmt"}`) != 0 {
		t.Fatal("quota and invalid-result fallback have different circuit behavior")
	}
}
