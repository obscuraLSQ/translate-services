package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/config"
)

func TestIdeaEntryPointSkipsAuthAndSharesTranslation(t *testing.T) {
	provider := &batchTestProvider{name: "test", response: batchTestResponse("你好", "世界")}
	cfg := &config.Config{
		Server:      config.ServerConfig{AccessToken: "test-token"},
		Translation: config.TranslationConfig{Model: "llm"},
	}
	s := newBatchTestServer(t, cfg, provider)
	target := ideaV1Route + "?params.client=gtx&query.text=hello&query.source_language=en&query.target_language=zh-CN&key=plugin-key"
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	if w.Code != http.StatusOK || provider.calls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", w.Code, provider.calls, w.Body)
	}
	if provider.q != "hello" || provider.sl != "en" || provider.tl != "zh-CN" || provider.model != "llm" {
		t.Fatalf("unexpected provider input: %+v", provider)
	}
	var result ideaTranslation
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Translation != "你好\n世界" || result.SourceLanguage != "en" ||
		len(result.DetectedLanguages.SourceLanguages) != 1 || result.DetectedLanguages.SourceLanguages[0] != "en" {
		t.Fatalf("unexpected v1 response: %+v", result)
	}
}

func TestIdeaAuthExemptionIsLimitedToRegisteredGETRoutes(t *testing.T) {
	provider := &batchTestProvider{name: "test", response: batchTestResponse("translated")}
	s := newBatchTestServer(t, &config.Config{Server: config.ServerConfig{AccessToken: "test-token"}}, provider)
	for _, test := range []struct{ method, target string }{
		{http.MethodGet, "/translate_a/single?q=hello&tl=zh&client=idea&key=test-token"},
		{http.MethodPost, "/translate_a/single"},
		{http.MethodPost, "/translate/batch"},
		{http.MethodGet, "/metrics"},
		{http.MethodGet, "/idea/translate_a/single"},
		{http.MethodPost, ideaV1Route},
		{http.MethodGet, "/idea/translate/batch"},
		{http.MethodGet, ideaV1Route + "/extra"},
	} {
		r := httptest.NewRequest(test.method, test.target, nil)
		r.Header.Set("User-Agent", "IntelliJ IDEA Translation")
		w := httptest.NewRecorder()
		s.echo.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized || provider.calls != 0 {
			t.Fatalf("%s %s: status=%d provider calls=%d", test.method, test.target, w.Code, provider.calls)
		}
	}
	for _, target := range []string{ideaV1Route + "?query.text=hello&query.target_language=zh", "/healthz", "/metrics"} {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("Authorization", "Bearer test-token")
		w := httptest.NewRecorder()
		s.echo.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("authorized %s: status=%d", target, w.Code)
		}
	}
	batch := requestBatch(t, s, batchRequest{Texts: []string{"hello"}, From: "en", To: "zh"}, "test-token")
	if batch.Code != http.StatusOK {
		t.Fatalf("authorized batch: status=%d", batch.Code)
	}
}

func TestIdeaV1SharesRequestValidation(t *testing.T) {
	provider := &batchTestProvider{name: "test", response: batchTestResponse("translated")}
	s := newBatchTestServer(t, &config.Config{Server: config.ServerConfig{AccessToken: "test-token"}}, provider)
	for _, query := range []string{
		"query.target_language=zh",
		"query.text=hello",
		"query.text=hello&query.target_language=auto",
		"query.text=" + url.QueryEscape(strings.Repeat("中", 6001)) + "&query.target_language=zh",
	} {
		w := httptest.NewRecorder()
		s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ideaV1Route+"?"+query, nil))
		if w.Code != http.StatusBadRequest || provider.calls != 0 {
			t.Fatalf("status=%d calls=%d", w.Code, provider.calls)
		}
	}
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ideaV1Route+"?query.text=hello&query.target_language=zh", nil))
	if w.Code != http.StatusOK || provider.sl != "auto" {
		t.Fatalf("status=%d source=%q", w.Code, provider.sl)
	}
}

func TestIdeaEntryPointRetainsBodyLimitsAndUpstreamErrors(t *testing.T) {
	provider := &batchTestProvider{name: "test"}
	s := newBatchTestServer(t, &config.Config{Server: config.ServerConfig{
		AccessToken: "test-token", MaxBodyBytes: 4,
	}}, provider)
	target := ideaV1Route + "?query.text=hello&query.target_language=zh"
	r := httptest.NewRequest(http.MethodGet, target, strings.NewReader("12345"))
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge || provider.calls != 0 {
		t.Fatalf("body limit: status=%d calls=%d", w.Code, provider.calls)
	}
	w = httptest.NewRecorder()
	s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	if w.Code != http.StatusBadGateway || provider.calls != 1 {
		t.Fatalf("empty upstream response: status=%d calls=%d", w.Code, provider.calls)
	}
}
