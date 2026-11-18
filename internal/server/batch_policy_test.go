package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/provider/deeplx"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func TestDeepLXBatchPreservesTextAndIgnoresBaiduLimits(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "cached"}[cached], func(t *testing.T) {
			var mu sync.Mutex
			var submitted []string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload deeplx.TranslationRequest
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				mu.Lock()
				submitted = append(submitted, payload.Text)
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(deeplx.TranslationResponse{
					Code: 200, Data: "译:" + payload.Text, SourceLang: "EN",
				})
			}))
			defer upstream.Close()
			provider, err := deeplx.NewGoogleTranslatorWithConfig(&deeplx.Config{APIKey: "sk-local-test", BaseURL: upstream.URL})
			if err != nil {
				t.Fatal(err)
			}
			var service translation.TranslationService = provider
			store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
			if cached {
				service = cache.NewCachedTranslationService(service, store, cache.CachedServiceConfig{Enabled: true})
			}
			s := newBatchTestServer(t, &config.Config{}, service)
			texts := []string{"<b>one</b>\n  next &amp;", " ", "<br>", strings.Repeat("x", 2001), strings.Repeat("😀", 1501)}
			check := func() {
				t.Helper()
				w := requestBatch(t, s, batchRequest{Texts: texts, From: "en", To: "zh"}, "")
				var results []batchTranslation
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != len(texts) {
					t.Fatalf("status=%d body=%s", w.Code, w.Body)
				}
				for i, text := range texts {
					want := "译:" + text
					if i == 1 {
						want = text
					}
					if results[i].Text != want {
						t.Fatalf("node %d changed", i)
					}
				}
			}
			check()
			if cached {
				select {
				case <-store.writes:
				case <-time.After(2 * time.Second):
					t.Fatal("missing batch cache write")
				}
				check()
			}
			mu.Lock()
			got := append([]string(nil), submitted...)
			mu.Unlock()
			want := []string{texts[0], texts[2], texts[3], texts[4]}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("DeepLX did not receive the original nonblank nodes exactly once")
			}
		})
	}
}

func TestBaiduBatchPolicySurvivesCacheAndFallback(t *testing.T) {
	var mu sync.Mutex
	var submitted []string
	record := func(q string) {
		mu.Lock()
		defer mu.Unlock()
		submitted = append(submitted, q)
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), submitted...)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/trans/vip/translate" {
			_ = r.ParseForm()
			record(r.Form.Get("q"))
			_, _ = w.Write([]byte(`{"error_code":54004,"error_msg":"quota"}`))
			return
		}
		var payload map[string]string
		_ = json.NewDecoder(r.Body).Decode(&payload)
		record(payload["q"])
		_, _ = w.Write([]byte(`{"from":"en","trans_result":[{"src":"hello again","dst":"你好"},{"src":"world","dst":"世界"}]}`))
	}))
	defer upstream.Close()
	text, err := baidu.NewBaiduTranslator(baidu.Config{AppID: "app", AppKey: "key", BaseURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	model, err := baidu.NewBaiduLLMTranslator(baidu.LLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: "nmt"})
	if err != nil {
		t.Fatal(err)
	}
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
	wrap := func(p translation.TranslationService) translation.TranslationService {
		return cache.NewCachedTranslationService(p, store, cache.CachedServiceConfig{Enabled: true})
	}
	chain, err := newBaiduFallbackChain(text, &baiduFallbackServices{nmt: model, llm: model}, wrap)
	if err != nil {
		t.Fatal(err)
	}
	s := newBatchTestServer(t, &config.Config{}, chain)
	// Oversized batches never reach a provider, including an open quota circuit.
	reject := func() {
		t.Helper()
		before := len(snapshot())
		for _, text := range []string{strings.Repeat("x", 2001), strings.Repeat("😀", 1501)} {
			w := requestBatch(t, s, batchRequest{Texts: []string{text}, To: "zh"}, "")
			if w.Code != 400 || !strings.Contains(w.Body.String(), "batch exceeds") {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
		}
		if len(snapshot()) != before {
			t.Fatal("invalid input reached upstream")
		}
	}
	reject()
	request := batchRequest{Texts: []string{"<b>hello</b>\n again", " ", "world", "<br>"}, To: "zh"}
	check := func() {
		t.Helper()
		w := requestBatch(t, s, request, "")
		var results []batchTranslation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &results) != nil {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
		want := []batchTranslation{{Text: "你好", Src: "en"}, {Text: " ", Src: "auto"}, {Text: "世界", Src: "en"}, {Text: "<br>", Src: "auto"}}
		if !reflect.DeepEqual(results, want) {
			t.Fatalf("mapping=%+v", results)
		}
	}
	check()
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("missing NMT batch cache write")
	}
	reject()
	check()
	if got := snapshot(); !reflect.DeepEqual(got, []string{"hello again\nworld", "hello again\nworld"}) {
		t.Fatalf("unexpected requests=%v", got)
	}
}
