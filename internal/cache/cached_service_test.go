package cache

import (
	"context"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

func TestNewCachedTranslationServiceDefaultsTTL(t *testing.T) {
	service := NewCachedTranslationService(nil, nil, CachedServiceConfig{Enabled: true})
	if service.ttl != 72*time.Hour {
		t.Fatalf("cache TTL = %s, want 72h", service.ttl)
	}
}

type cacheVariantService struct{}

func (cacheVariantService) Translate(context.Context, string, string, string, []string) (*translation.Response, error) {
	return nil, nil
}
func (cacheVariantService) TranslateWithModel(context.Context, string, string, string, []string, string) (*translation.Response, error) {
	return nil, nil
}
func (cacheVariantService) GetName() string   { return "Baidu" }
func (cacheVariantService) IsAvailable() bool { return true }
func (cacheVariantService) CacheKeyVariants(q, sl, tl, model string) []translator.CacheKeyVariant {
	return []translator.CacheKeyVariant{
		{Text: q, SourceLang: sl, TargetLang: tl, Model: model},
		{Text: q, SourceLang: "auto", TargetLang: tl, Model: model},
	}
}

func TestCacheKeyVariantsRemoveDuplicateDetectedLanguage(t *testing.T) {
	service := NewCachedTranslationService(cacheVariantService{}, nil, CachedServiceConfig{})
	variants := service.cacheKeyVariants("hello", "en", "zh", "", &translation.Response{Src: "en"})
	if len(variants) != 2 {
		t.Fatalf("variant count = %d, want 2", len(variants))
	}
}
