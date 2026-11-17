package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

func TestSingleOnlyProviderSupportsBatchCacheAndGoogleRoute(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload translator.TranslationRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		calls = append(calls, payload.Text)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(translator.TranslationResponse{
			Code: 200, Data: "译:" + payload.Text, SourceLang: "EN", TargetLang: "ZH",
		})
	}))
	defer upstream.Close()
	provider, err := translator.NewGoogleTranslatorWithConfig(&translator.TranslationServiceConfig{APIKey: "sk-local-test", BaseURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := any(provider).(translator.BatchTranslationService); ok {
		t.Fatal("test requires a provider without native batch support")
	}
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
	cached := cache.NewCachedTranslationService(provider, store, cache.CachedServiceConfig{Enabled: true})
	s := newBatchTestServer(t, &config.Config{}, cached)
	request := batchRequest{Texts: []string{"one", " ", "two", "one"}, From: "en", To: "zh"}
	check := func() {
		t.Helper()
		w := requestBatch(t, s, request, "")
		var result []batchTranslation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
		want := []batchTranslation{{Text: "译:one", Src: "en"}, {Text: " ", Src: "en"}, {Text: "译:two", Src: "en"}, {Text: "译:one", Src: "en"}}
		if !reflect.DeepEqual(result, want) {
			t.Fatalf("result=%+v", result)
		}
	}
	check()
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("batch result not cached")
	}
	check()
	mu.Lock()
	got := append([]string(nil), calls...)
	mu.Unlock()
	if !reflect.DeepEqual(got, []string{"one", "two", "one"}) {
		t.Fatalf("batch must call in order and then use cache: %v", got)
	}
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/translate_a/single?q=single&sl=en&tl=zh", nil))
	var single translation.Response
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &single) != nil || len(single.Sentences) != 1 || single.Sentences[0].Trans != "译:single" {
		t.Fatalf("Google response: %d %s", w.Code, w.Body)
	}
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("single result not cached")
	}
}
