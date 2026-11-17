package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

func TestSelectBaiduFallbackOnlyForGeneralTranslation(t *testing.T) {
	cfg := &config.Config{Translation: config.TranslationConfig{
		ServiceType:          "baidu",
		BaiduFallbackEnabled: true,
		Baidu:                config.BaiduConfig{AppID: "app", AppKey: "key"},
		BaiduLLM: config.BaiduLLMConfig{
			AppID: "app", APIKey: "key", BaseURL: "https://example.test",
		},
	}}
	service, err := selectBaiduFallback(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := service.nmt.(*translator.BaiduLLMTranslator); !ok {
		t.Fatalf("nmt service = %T, want *BaiduLLMTranslator", service.nmt)
	}
	if _, ok := service.llm.(*translator.BaiduLLMTranslator); !ok {
		t.Fatalf("llm service = %T, want *BaiduLLMTranslator", service.llm)
	}

	cfg.Translation.ServiceType = "baidu_llm"
	cfg.Translation.BaiduFallbackEnabled = false
	service, err = selectBaiduFallback(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if service != nil {
		t.Fatalf("direct LLM should not use fallback: %T", service)
	}
}

type quotaTextProvider struct {
	calls int
}

func (p *quotaTextProvider) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return p.TranslateWithModel(ctx, q, sl, tl, dt, "")
}
func (p *quotaTextProvider) TranslateWithModel(context.Context, string, string, string, []string, string) (*translation.Response, error) {
	p.calls++
	return nil, &translator.BaiduAPIError{Code: translator.BaiduCodeQuotaExhausted, Message: "text quota"}
}
func (*quotaTextProvider) GetName() string   { return "Baidu" }
func (*quotaTextProvider) IsAvailable() bool { return true }

type fallbackMemoryCache struct {
	mu     sync.Mutex
	values map[string][]byte
	writes chan struct{}
}

func (c *fallbackMemoryCache) Get(_ context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.values[key], nil
}
func (c *fallbackMemoryCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	c.mu.Lock()
	c.values[key] = value
	c.mu.Unlock()
	c.writes <- struct{}{}
	return nil
}
func (c *fallbackMemoryCache) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.values, key)
	return nil
}
func (*fallbackMemoryCache) Ping(context.Context) error { return nil }
func (*fallbackMemoryCache) Close() error               { return nil }

func TestBaiduFallbackChainUsesNMTThenLLMAndModelSpecificCache(t *testing.T) {
	models := make(chan string, 4)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		model := payload["model_type"]
		models <- model
		w.Header().Set("Content-Type", "application/json")
		if model == "nmt" {
			_, _ = w.Write([]byte(`{"error_code":54004,"error_msg":"nmt quota"}`))
			return
		}
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"hello","dst":"llm result"}]}`))
	}))
	defer ts.Close()
	cfg := &config.Config{Translation: config.TranslationConfig{
		ServiceType: "baidu", BaiduFallbackEnabled: true,
		BaiduLLM: config.BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: ts.URL, ModelType: "configured-model"},
	}}
	tiers, err := selectBaiduFallback(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
	withCache := func(service translator.TranslationService) translator.TranslationService {
		return cache.NewCachedTranslationService(service, store, cache.CachedServiceConfig{Enabled: true})
	}
	text := &quotaTextProvider{}
	chain, err := newBaiduFallbackChain(text, tiers, withCache)
	if err != nil {
		t.Fatal(err)
	}
	translate := func() {
		t.Helper()
		response, err := chain.TranslateWithModel(context.Background(), "hello", "en", "zh", nil, "request-model")
		if err != nil || response == nil || response.Sentences[0].Trans != "llm result" {
			t.Fatalf("response=%v err=%v", response, err)
		}
	}
	translate()
	for _, want := range []string{"nmt", "llm"} {
		select {
		case got := <-models:
			if got != want {
				t.Fatalf("upstream model=%q, want %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing upstream request")
		}
	}
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("LLM result was not cached")
	}
	keys := cache.NewKeyGenerator()
	llmKey := keys.Generate("BaiduLLM", "hello", "en", "zh", "llm")
	nmtKey := keys.Generate("BaiduLLM", "hello", "en", "zh", "nmt")
	if value, _ := store.Get(context.Background(), llmKey); value == nil {
		t.Fatal("missing llm cache entry")
	}
	if value, _ := store.Get(context.Background(), nmtKey); value != nil {
		t.Fatal("llm response must not populate the nmt cache")
	}
	translate()
	if text.calls != 1 {
		t.Fatalf("text calls=%d, want 1", text.calls)
	}
	if len(models) != 0 {
		t.Fatal("exhausted nmt should be skipped and llm should hit cache")
	}
}
