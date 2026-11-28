package cache

import (
	"bytes"
	"context"
	"errors"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
	"strings"
	"testing"
)

func TestCacheErrorsDoNotLogStoredValuesOrKeys(t *testing.T) {
	var out bytes.Buffer
	logger := zerolog.New(&out).Level(zerolog.DebugLevel)
	store := &concurrencyCache{values: make(map[string][]byte), writeErr: errors.New("PRIVATE_BODY PRIVATE_KEY")}
	provider := concurrencyProvider{fn: func(context.Context) (*translation.BatchResult, error) {
		return &translation.BatchResult{SourceLang: "en", Segments: []translation.Segment{{Text: "PRIVATE_TRANSLATION"}}}, nil
	}}
	c := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true}, WithLogger(&logger))
	// Call the load/write seam synchronously so every log has completed.
	result, write, err := c.translateBatchCached(context.Background(), []string{"PRIVATE_BODY"}, "en", "zh", "")
	if err != nil || result == nil || write == nil {
		t.Fatalf("result=%v err=%v", result, err)
	}
	write()
	if strings.Contains(out.String(), "PRIVATE_") || strings.Contains(out.String(), "\"error\":") || strings.Contains(out.String(), "\"key\":") {
		t.Fatal("cache failure leaked data")
	}
}
