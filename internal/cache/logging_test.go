package cache

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

func TestCacheErrorsDoNotLogStoredValuesOrKeys(t *testing.T) {
	var out bytes.Buffer
	logger := zerolog.New(&out).Level(zerolog.DebugLevel)
	store := &concurrencyCache{values: map[string][]byte{"PRIVATE_KEY": []byte(`{"version":"PRIVATE_BODY"}`)}, writeErr: errors.New("PRIVATE_BODY PRIVATE_KEY")}
	c := NewCachedTranslationService(nil, store, CachedServiceConfig{Enabled: true}, WithLogger(&logger))
	if _, err := c.getFromCache(context.Background(), "PRIVATE_KEY"); err == nil {
		t.Fatal("expected corrupt cache error")
	}
	// Test the synchronous write helper so every log has completed before checking.
	c.service = cacheVariantService{}
	c.saveToCache(context.Background(), "PRIVATE_KEY", "PRIVATE_BODY", "en", "zh", "", &translation.Response{Src: "en", Sentences: []translation.Sentence{{Trans: "PRIVATE_TRANSLATION"}}})
	if strings.Contains(out.String(), "PRIVATE_") || strings.Contains(out.String(), `"error":`) || strings.Contains(out.String(), `"key":`) {
		t.Fatal("cache failure leaked data")
	}
}
