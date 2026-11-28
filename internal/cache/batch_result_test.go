package cache

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type neutralBatchProvider struct {
	calls int
}

func (p *neutralBatchProvider) TranslateBatch(_ context.Context, _ []string, _, _, _ string) (*translation.BatchResult, error) {
	p.calls++
	return &translation.BatchResult{
		SourceLang: "en",
		Segments:   []translation.Segment{{Original: "one", Text: "一"}, {Original: "two", Text: "二"}},
	}, nil
}

func (*neutralBatchProvider) GetName() string   { return "neutral-batch-test" }
func (*neutralBatchProvider) IsAvailable() bool { return true }

func TestBatchCacheUsesNeutralSchemaAndIgnoresLegacyNamespace(t *testing.T) {
	p := &neutralBatchProvider{}
	store := &concurrencyCache{values: make(map[string][]byte)}
	service := NewCachedTranslationService(p, store, CachedServiceConfig{Enabled: true})
	texts := []string{"one", "two"}
	encoded, _ := json.Marshal(texts)
	legacyKey := service.keyGenerator.Generate("batch-v1-"+p.GetName(), string(encoded), "en", "zh", "")
	store.values[legacyKey] = []byte(`{"src":"en","sentences":[{"trans":"old1"},{"trans":"old2"}]}`)

	result, err := service.TranslateBatch(context.Background(), texts, "en", "zh", "")
	if err != nil || result.Segments[0].Text != "一" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	awaitCacheIdle(t, service)
	result.Segments[0].Text = "caller mutation"
	key := service.keyGenerator.Generate("batch-v2-"+p.GetName(), string(encoded), "en", "zh", "")
	store.mu.Lock()
	data := string(store.values[key])
	store.mu.Unlock()
	if !strings.Contains(data, `"segments"`) || strings.Contains(data, `"sentences"`) || strings.Contains(data, "caller mutation") {
		t.Fatalf("unexpected neutral cache: %s", data)
	}
	hit, err := service.TranslateBatch(context.Background(), texts, "en", "zh", "")
	if err != nil || hit.SourceLang != "en" || hit.Segments[0].Text != "一" || p.calls != 1 {
		t.Fatalf("hit=%+v err=%v calls=%d", hit, err, p.calls)
	}
}

func TestBatchCacheValidatesInputAndNormalizesNilContext(t *testing.T) {
	provider := concurrencyProvider{fn: func(ctx context.Context) (*translation.BatchResult, error) {
		if ctx == nil {
			t.Fatal("provider context must be nonnil")
		}
		return &translation.BatchResult{Segments: []translation.Segment{{Text: "一"}}}, nil
	}}
	store := &concurrencyCache{values: make(map[string][]byte)}
	cached := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true})
	if result, err := cached.TranslateBatch(nil, []string{"one"}, "en", "zh", ""); err != nil || result == nil {
		t.Fatalf("result=%v err=%v", result, err)
	}
	awaitCacheIdle(t, cached)
	for _, texts := range [][]string{nil, {" "}, {"one", ""}} {
		if result, err := cached.TranslateBatch(nil, texts, "en", "zh", ""); err == nil || result != nil {
			t.Fatalf("invalid input result=%v err=%v", result, err)
		}
	}
}
