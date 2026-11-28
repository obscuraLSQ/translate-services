package cache

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func cacheMetric(t *testing.T, series string) float64 {
	t.Helper()
	w := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, line := range strings.Split(w.Body.String(), "\n") {
		if value, ok := strings.CutPrefix(line, series+" "); ok {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	}
	return 0
}

func TestMetricsSeparateRedisHitsFromSharedResults(t *testing.T) {
	const hit = `translation_cache_lookups_total{mode="batch",outcome="hit",service="concurrency-test"}`
	const miss = `translation_cache_lookups_total{mode="batch",outcome="miss",service="concurrency-test"}`
	const shared = `translation_shared_results_total{layer="redis",service="concurrency-test"}`
	beforeHit, beforeMiss, beforeShared := cacheMetric(t, hit), cacheMetric(t, miss), cacheMetric(t, shared)
	var calls atomic.Int32
	provider := concurrencyProvider{fn: func(context.Context) (*translation.BatchResult, error) {
		calls.Add(1)
		return &translation.BatchResult{SourceLang: "en", Segments: []translation.Segment{{Text: "你好"}}}, nil
	}}
	store := &concurrencyCache{values: make(map[string][]byte), writeStarted: make(chan struct{}), allowWrite: make(chan struct{})}
	service := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true})
	defer func() {
		select {
		case <-store.allowWrite:
		default:
			close(store.allowWrite)
		}
	}()
	invoke := func() {
		t.Helper()
		if _, err := service.TranslateBatch(context.Background(), []string{"hello"}, "en", "zh", ""); err != nil {
			t.Fatal(err)
		}
	}
	invoke()
	awaitConcurrency(t, store.writeStarted)
	invoke() // Reuse the ready flight while Redis SET is still blocked.
	if cacheMetric(t, hit) != beforeHit || cacheMetric(t, shared) != beforeShared+1 {
		t.Fatal("a shared result was counted as a Redis hit")
	}
	close(store.allowWrite)
	awaitCacheIdle(t, service)
	invoke() // This time the completed translation really comes from Redis.
	if calls.Load() != 1 || cacheMetric(t, hit) != beforeHit+1 || cacheMetric(t, miss) != beforeMiss+1 || cacheMetric(t, shared) != beforeShared+1 {
		t.Fatal("cache/shared metrics do not match the one upstream call")
	}
}
