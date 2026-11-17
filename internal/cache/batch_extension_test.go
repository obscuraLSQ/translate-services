package cache

import (
	"context"
	"errors"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func TestSequentialBatchFailureDoesNotCachePartialResults(t *testing.T) {
	want := errors.New("second node failed")
	calls := 0
	provider := concurrencyProvider{fn: func(context.Context) (*translation.Response, error) {
		calls++
		if calls%2 == 0 {
			return nil, want
		}
		return &translation.Response{Src: "en", Sentences: []translation.Sentence{{Trans: "first"}}}, nil
	}}
	store := &concurrencyCache{values: make(map[string][]byte)}
	service := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true})
	for i := 0; i < 2; i++ {
		response, err := service.TranslateBatch(context.Background(), []string{"one", "two", "three"}, "en", "zh", "")
		if response != nil || !errors.Is(err, want) {
			t.Fatalf("response=%v err=%v", response, err)
		}
		awaitCacheIdle(t, service)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if calls != 4 || len(store.values) != 0 {
		t.Fatalf("calls=%d cached=%d; failure must stop the batch and a later call must retry", calls, len(store.values))
	}
}
