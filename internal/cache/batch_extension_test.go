package cache

import (
	"context"
	"errors"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func TestInvalidBatchDoesNotCachePartialResults(t *testing.T) {
	want := errors.New("second node failed")
	calls := 0
	provider := concurrencyProvider{fn: func(context.Context) (*translation.BatchResult, error) {
		calls++
		if calls%2 == 0 {
			return nil, want
		}
		return &translation.BatchResult{SourceLang: "en", Segments: []translation.Segment{{Text: "first"}}}, nil
	}}
	store := &concurrencyCache{values: make(map[string][]byte)}
	service := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true})
	for i := 0; i < 2; i++ {
		response, err := service.TranslateBatch(context.Background(), []string{"one", "two", "three"}, "en", "zh", "")
		if response != nil || (i == 0 && !errors.Is(err, translation.ErrBatchResult)) || (i == 1 && !errors.Is(err, want)) {
			t.Fatalf("response=%v err=%v", response, err)
		}
		awaitCacheIdle(t, service)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if calls != 2 || len(store.values) != 0 {
		t.Fatalf("calls=%d cached=%d; failure must stop the batch and a later call must retry", calls, len(store.values))
	}
}
