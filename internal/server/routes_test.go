package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/config"
)

func TestWebpageTranslationRoutes(t *testing.T) {
	provider := &batchTestProvider{name: "test", response: batchTestResponse("translated")}
	s := newBatchTestServer(t, &config.Config{}, provider)
	for _, test := range []struct {
		method, target, contentType, body string
	}{
		{http.MethodGet, "/translate_a/single?q=hello&sl=en&tl=zh-CN", "", ""},
		{http.MethodPost, "/translate_a/single", "application/json", "{\"q\":\"hello\",\"sl\":\"en\",\"tl\":\"zh-CN\"}"},
		{http.MethodPost, "/translate_a/single", "application/x-www-form-urlencoded", "q=hello&sl=en&tl=zh-CN"},
		{http.MethodPost, "/translate/batch", "application/json", "{\"texts\":[\"hello\"],\"from\":\"en\",\"to\":\"zh-CN\"}"},
	} {
		t.Run(test.method+" "+test.target+" "+test.contentType, func(t *testing.T) {
			before := provider.calls
			request := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
			if test.contentType != "" {
				request.Header.Set("Content-Type", test.contentType)
			}
			response := httptest.NewRecorder()
			s.echo.ServeHTTP(response, request)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "translated") || provider.calls != before+1 {
				t.Fatalf("status=%d body=%s provider calls=%d", response.Code, response.Body, provider.calls-before)
			}
		})
	}
}

func TestDocumentCompatibilityRoutesAreRemoved(t *testing.T) {
	provider := &batchTestProvider{name: "test", response: batchTestResponse("translated")}
	s := newBatchTestServer(t, &config.Config{}, provider)
	for _, test := range []struct {
		method, target, body string
	}{
		{http.MethodPost, "/translate_a/t?client=te&sl=en&tl=zh-CN&format=html&tk=token", "q=%3Cp%3Ehello%3C%2Fp%3E"},
		{http.MethodGet, "/translate_a/element.js", ""},
	} {
		t.Run(test.target, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response := httptest.NewRecorder()
			s.echo.ServeHTTP(response, request)
			if response.Code != http.StatusNotFound {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
			if provider.calls != 0 {
				t.Fatal("removed routes must not call the translation provider")
			}
		})
	}
}
