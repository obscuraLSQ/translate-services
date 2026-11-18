package app

import (
	"context"
	"errors"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/provider/deeplx"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type ownedCache struct {
	fallbackMemoryCache
	closes int
	err    error
}

func (c *ownedCache) Close() error { c.closes++; return c.err }

func TestApplicationSelectsProvidersAndOwnsSharedCache(t *testing.T) {
	for _, kind := range []string{"deeplx", "baidu", "baidu_llm", "fallback"} {
		t.Run(kind, func(t *testing.T) {
			cfg := &config.Config{Translation: config.TranslationConfig{
				ServiceType: kind, APIKey: "sk-local-test",
				Baidu:    config.BaiduConfig{AppID: "app", AppKey: "key"},
				BaiduLLM: config.BaiduLLMConfig{AppID: "app", APIKey: "key", ModelType: "nmt", BaseURL: "https://example.test"},
			}}
			if kind == "fallback" {
				cfg.Translation.ServiceType = "baidu"
				cfg.Translation.BaiduFallbackEnabled = true
			}
			opened := 0
			closeErr := errors.New("cache close error")
			store := &ownedCache{err: closeErr}
			open := func(config.CacheConfig) (cache.Cache, error) { opened++; return store, nil }
			uncached, err := newServices(cfg, nil, open)
			if err != nil || opened != 0 {
				t.Fatalf("uncached=%v err=%v opened=%d", uncached, err, opened)
			}
			switch kind {
			case "deeplx":
				if _, ok := uncached.TranslationService.(*deeplx.GoogleTranslator); !ok {
					t.Fatalf("provider=%T", uncached.TranslationService)
				}
			case "baidu":
				if _, ok := uncached.TranslationService.(*baidu.BaiduTranslator); !ok {
					t.Fatalf("provider=%T", uncached.TranslationService)
				}
			case "baidu_llm":
				if _, ok := uncached.TranslationService.(*baidu.BaiduLLMTranslator); !ok {
					t.Fatalf("provider=%T", uncached.TranslationService)
				}
			case "fallback":
				if _, ok := uncached.TranslationService.(*baidu.BaiduFallbackService); !ok {
					t.Fatalf("provider=%T", uncached.TranslationService)
				}
			}
			if err := uncached.Close(); err != nil {
				t.Fatal(err)
			}
			cfg.Cache.Enabled = true
			cached, err := newServices(cfg, nil, open)
			if err != nil || opened != 1 {
				t.Fatalf("cached=%v err=%v opened=%d", cached, err, opened)
			}
			// The fallback remains outside per-tier decorators, preserving raw probes.
			if kind == "fallback" {
				if _, ok := cached.TranslationService.(*baidu.BaiduFallbackService); !ok {
					t.Fatalf("fallback must not be wrapped as a whole: %T", cached.TranslationService)
				}
			} else if _, ok := cached.TranslationService.(*cache.CachedTranslationService); !ok {
				t.Fatalf("missing cache decorator: %T", cached.TranslationService)
			}
			for i := 0; i < 2; i++ {
				if err := cached.Close(); !errors.Is(err, closeErr) {
					t.Fatalf("close error=%v", err)
				}
			}
			if store.closes != 1 {
				t.Fatalf("shared cache closed %d times", store.closes)
			}
		})
	}
}

func TestApplicationCacheFailureKeepsProviderAvailable(t *testing.T) {
	cfg := &config.Config{
		Translation: config.TranslationConfig{ServiceType: "baidu", Baidu: config.BaiduConfig{AppID: "app", AppKey: "key"}},
		Cache:       config.CacheConfig{Enabled: true},
	}
	services, err := newServices(cfg, nil, func(config.CacheConfig) (cache.Cache, error) {
		return nil, errors.New("cache unavailable")
	})
	if err != nil || !services.TranslationService.IsAvailable() || services.cache != nil {
		t.Fatalf("services=%+v err=%v", services, err)
	}
	if _, ok := services.TranslationService.(*baidu.BaiduTranslator); !ok {
		t.Fatalf("provider=%T", services.TranslationService)
	}
	if err := services.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestApplicationRejectsInvalidSetupBeforeOpeningCache(t *testing.T) {
	for _, cfg := range []*config.Config{
		nil,
		{Translation: config.TranslationConfig{ServiceType: "unknown"}, Cache: config.CacheConfig{Enabled: true}},
		{Translation: config.TranslationConfig{ServiceType: "baidu"}, Cache: config.CacheConfig{Enabled: true}},
		{Translation: config.TranslationConfig{ServiceType: "deeplx", APIKey: "sk-local", BaiduFallbackEnabled: true}, Cache: config.CacheConfig{Enabled: true}},
		{Translation: config.TranslationConfig{ServiceType: "baidu", Baidu: config.BaiduConfig{AppID: "app", AppKey: "key"}, BaiduFallbackEnabled: true}, Cache: config.CacheConfig{Enabled: true}},
	} {
		services, err := newServices(cfg, nil, func(config.CacheConfig) (cache.Cache, error) {
			t.Fatal("invalid provider/fallback configuration must not allocate cache resources")
			return nil, nil
		})
		if err == nil || services != nil {
			t.Fatalf("services=%v err=%v", services, err)
		}
	}
}

func TestApplicationFallbackDecoratesEachTierOnce(t *testing.T) {
	primary, nmt, llm := &quotaTextProvider{}, &quotaTextProvider{}, &quotaTextProvider{}
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 8)}
	wrapped := map[any]int{}
	chain, err := newBaiduFallbackChain(primary, &baiduFallbackServices{nmt: nmt, llm: llm},
		func(provider translation.TranslationService) translation.TranslationService {
			wrapped[provider]++
			return cache.NewCachedTranslationService(provider, store, cache.CachedServiceConfig{Enabled: true})
		})
	if err != nil || chain == nil {
		t.Fatalf("chain=%v err=%v", chain, err)
	}
	for _, provider := range []any{primary, nmt, llm} {
		if wrapped[provider] != 1 {
			t.Fatalf("provider %p wrapped %d times", provider, wrapped[provider])
		}
	}
	// Quota failure at every tier must return an error; construction does not translate.
	_, err = chain.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
	if err == nil || primary.calls != 1 || nmt.calls != 1 || llm.calls != 1 {
		t.Fatalf("err=%v calls=%d/%d/%d", err, primary.calls, nmt.calls, llm.calls)
	}
}
