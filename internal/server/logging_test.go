package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

// Cache writes and HTTP completion may log from different goroutines.
type privacyLogBuffer struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *privacyLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}

func (b *privacyLogBuffer) snapshot() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.String()
}

func privacyEvents(t *testing.T, logs string) []map[string]any {
	t.Helper()
	for _, secret := range []string{"PRIVATE_SOURCE", "PRIVATE_TRANSLATION", "PRIVATE_TOKEN", "PRIVATE_ERROR", "PRIVATE_REFERENCE"} {
		if strings.Contains(logs, secret) {
			t.Fatalf("sensitive content leaked: %s", secret)
		}
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"orig", "trans", "orig_summary", "uri", "ip", "key", "error", "base_url"} {
			if _, exists := event[field]; exists {
				t.Fatalf("unsafe log field: %s", field)
			}
		}
		events = append(events, event)
	}
	return events
}

func TestTranslationLogsExcludeContentAcrossRoutesAndErrors(t *testing.T) {
	for _, mode := range []string{"single_get", "single_json", "single_form", "batch", "empty_batch", "failure", "invalid_count", "invalid_json", "panic", "unmatched"} {
		t.Run(mode, func(t *testing.T) {
			provider := &batchTestProvider{name: "test", response: batchTestResponse("PRIVATE_TRANSLATION")}
			s := newBatchTestServer(t, &config.Config{}, provider)
			var out privacyLogBuffer
			logger := zerolog.New(&out).Level(zerolog.DebugLevel)
			s.logger = &logger
			target, method, contentType, body := "/translate_a/single?q=PRIVATE_SOURCE&sl=en&tl=zh-CN", "GET", "", ""
			wantStatus := 200
			switch mode {
			case "single_json":
				method, target, contentType, body = "POST", "/translate_a/single", "application/json", `{"q":"PRIVATE_SOURCE","sl":"en","tl":"zh-CN"}`
			case "single_form":
				method, target, contentType, body = "POST", "/translate_a/single", "application/x-www-form-urlencoded", "q=PRIVATE_SOURCE&sl=en&tl=zh-CN"
			case "batch", "empty_batch", "invalid_count":
				method, target, contentType, body = "POST", "/translate/batch", "application/json", `{"texts":["PRIVATE_SOURCE"," ","PRIVATE_SOURCE"],"from":"en","to":"zh-CN"}`
				provider.response = batchTestResponse("PRIVATE_TRANSLATION", "PRIVATE_TRANSLATION")
				if mode == "empty_batch" {
					body = `{"texts":[" ","<br>"],"to":"zh-CN"}`
				}
				if mode == "invalid_count" {
					provider.response = batchTestResponse("PRIVATE_TRANSLATION")
					wantStatus = 502
				}
			case "invalid_json":
				method, target, contentType, body, wantStatus = "POST", "/translate_a/single", "application/json", `{"q":"PRIVATE_SOURCE","sl":123,"tl":"zh"}`, 400
			case "failure":
				failing := &privacyFailingProvider{err: errors.New("PRIVATE_ERROR PRIVATE_SOURCE PRIVATE_TOKEN")}
				s.translationService = failing
				wantStatus = 502
			case "panic":
				s.echo.GET("/panic", func(echo.Context) error { panic("PRIVATE_ERROR PRIVATE_SOURCE") })
				target, wantStatus = "/panic", 500
			case "unmatched":
				target, wantStatus = "/PRIVATE_SOURCE?key=PRIVATE_TOKEN", 404
			}
			r := httptest.NewRequest(method, target, strings.NewReader(body))
			r.Header.Set("Content-Type", contentType)
			r.Header.Set("Authorization", "Bearer PRIVATE_TOKEN")
			w := httptest.NewRecorder()
			s.echo.ServeHTTP(w, r)
			if w.Code != wantStatus {
				t.Fatalf("status=%d want=%d", w.Code, wantStatus)
			}
			events := privacyEvents(t, out.snapshot())
			var completion map[string]any
			for _, event := range events {
				if event["request_id"] != w.Header().Get("X-Request-ID") || event["request_id"] == "" {
					t.Fatalf("missing request correlation: event=%v response_id=%q", event, w.Header().Get("X-Request-ID"))
				}
				if event["message"] == "翻译成功" || event["message"] == "批量翻译成功" {
					completion = event
				}
			}
			if wantStatus == 200 {
				if completion == nil || completion["duration_ms"] == nil || completion["input_chars"] == nil || completion["status"] != float64(200) {
					t.Fatal("missing safe completion statistics")
				}
				if mode == "batch" && (completion["original_segments"] != float64(3) || completion["submitted_segments"] != float64(2) || completion["returned_segments"] != float64(2)) {
					t.Fatalf("wrong batch counts: %v", completion)
				}
			}
		})
	}
}

type privacyFailingProvider struct {
	batchTestProvider
	err error
}

func (p *privacyFailingProvider) TranslateWithModel(_ context.Context, _, _, _ string, _ []string, _ string) (*translation.Response, error) {
	return nil, p.err
}

func (p *privacyFailingProvider) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return p.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

func TestBaiduLogsCorrelateFallbackAndCacheWithoutPayload(t *testing.T) {
	for _, mode := range []string{"single", "batch"} {
		t.Run(mode, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/trans/vip/translate" {
					_, _ = w.Write([]byte(`{"error_code":54004,"error_msg":"PRIVATE_ERROR PRIVATE_SOURCE"}`))
				} else {
					_, _ = w.Write([]byte(`{"from":"en","trans_result":[{"src":"PRIVATE_SOURCE","dst":"PRIVATE_TRANSLATION"}]}`))
				}
			}))
			defer upstream.Close()
			text, err := baidu.NewBaiduTranslator(baidu.Config{AppID: "test", AppKey: "PRIVATE_TOKEN", BaseURL: upstream.URL})
			if err != nil {
				t.Fatal(err)
			}
			model, err := baidu.NewBaiduLLMTranslator(baidu.LLMConfig{AppID: "test", APIKey: "PRIVATE_TOKEN", Reference: "PRIVATE_REFERENCE", ModelType: "nmt", BaseURL: upstream.URL + "/model?key=PRIVATE_TOKEN"})
			if err != nil {
				t.Fatal(err)
			}
			var out privacyLogBuffer
			logger := zerolog.New(&out).Level(zerolog.DebugLevel)
			store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
			wrap := func(p translation.TranslationService) translation.TranslationService {
				return cache.NewCachedTranslationService(p, store, cache.CachedServiceConfig{Enabled: true}, cache.WithLogger(&logger))
			}
			chain, err := newBaiduFallbackChain(text, &baiduFallbackServices{nmt: model, llm: model}, wrap)
			if err != nil {
				t.Fatal(err)
			}
			s := newBatchTestServer(t, &config.Config{}, chain)
			s.logger = &logger
			call := func() string {
				var w *httptest.ResponseRecorder
				if mode == "batch" {
					w = requestBatch(t, s, batchRequest{Texts: []string{"PRIVATE_SOURCE"}, From: "en", To: "zh"}, "")
				} else {
					w = httptest.NewRecorder()
					s.echo.ServeHTTP(w, httptest.NewRequest("GET", "/translate_a/single?q="+url.QueryEscape("PRIVATE_SOURCE")+"&sl=en&tl=zh", nil))
				}
				if w.Code != 200 || !strings.Contains(w.Body.String(), "PRIVATE_TRANSLATION") {
					t.Fatal("translation behavior changed")
				}
				return w.Header().Get("X-Request-ID")
			}
			firstID := call()
			select {
			case <-store.writes:
			case <-time.After(2 * time.Second):
				t.Fatal("cache write missing")
			}
			secondID := call()
			events := privacyEvents(t, out.snapshot())
			fallback, hit, modelResponse := false, false, false
			for _, event := range events {
				if event["message"] == "translation_tier_failed" && event["request_id"] == firstID && event["fallback"] == true && event["provider_code"] == float64(54004) {
					fallback = true
				}
				if event["message"] == "translation_cache" && event["request_id"] == secondID && event["cache_hit"] == true {
					hit = true
				}
				if event["message"] == "upstream_response" && event["request_id"] == firstID && event["model"] == "nmt" && event["returned_segments"] == float64(1) {
					modelResponse = true
				}
			}
			if !fallback || !hit || !modelResponse {
				t.Fatalf("missing diagnostics: fallback=%v cache=%v upstream=%v", fallback, hit, modelResponse)
			}
		})
	}
}
