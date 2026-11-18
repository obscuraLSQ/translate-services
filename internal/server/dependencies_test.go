package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/app"
	"github.com/obscuraLSQ/translate-services/internal/config"
)

func TestServerRequiresAssembledTranslationService(t *testing.T) {
	for _, deps := range []*Dependencies{nil, {}} {
		if server, err := New(&config.Config{}, nil, deps); err == nil || server != nil {
			t.Fatalf("server=%v err=%v", server, err)
		}
	}
	if server, err := New(nil, nil, &Dependencies{TranslationService: &batchTestProvider{}}); err == nil || server != nil {
		t.Fatalf("server=%v err=%v", server, err)
	}
}

func TestApplicationServiceSupportsBothHTTPProtocols(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":"translated","source_lang":"EN"}`))
	}))
	defer upstream.Close()
	cfg := &config.Config{Translation: config.TranslationConfig{
		ServiceType: "deeplx", APIKey: "sk-local-test", BaseURL: upstream.URL,
	}}
	services, err := app.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer services.Close()
	server := newBatchTestServer(t, cfg, services.TranslationService)
	batch := requestBatch(t, server, batchRequest{Texts: []string{"one", "two"}, From: "en", To: "zh"}, "")
	if batch.Code != 200 || strings.Count(batch.Body.String(), `"text":"translated"`) != 2 || strings.Contains(batch.Body.String(), "sentences") {
		t.Fatalf("batch=%d %s", batch.Code, batch.Body)
	}
	single := httptest.NewRecorder()
	server.echo.ServeHTTP(single, httptest.NewRequest(http.MethodGet, "/translate_a/single?q=one&sl=en&tl=zh", nil))
	if single.Code != 200 || !strings.Contains(single.Body.String(), `"trans":"translated"`) || !strings.Contains(single.Body.String(), "sentences") {
		t.Fatalf("single=%d %s", single.Code, single.Body)
	}
}

func TestServerDoesNotConstructConfiguredProvidersOrCache(t *testing.T) {
	provider := &batchTestProvider{name: "injected"}
	cfg := &config.Config{
		Translation: config.TranslationConfig{ServiceType: "unknown", BaiduFallbackEnabled: true},
		Cache:       config.CacheConfig{Enabled: true, Addr: "invalid:0"},
	}
	server := newBatchTestServer(t, cfg, provider)
	if server.translationService != provider {
		t.Fatalf("HTTP server changed injected service: %T", server.translationService)
	}
}
