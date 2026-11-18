package server

import (
	"context"
	"sync"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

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

// HTTP test fixture; production assembly belongs to internal/app.
type baiduFallbackServices struct {
	nmt translation.TranslationService
	llm translation.TranslationService
}

func newBaiduFallbackChain(primary translation.TranslationService, tiers *baiduFallbackServices, withCache func(translation.TranslationService) translation.TranslationService) (*translator.BaiduFallbackService, error) {
	nmt, err := translator.NewBaiduNMTFallbackService(withCache(tiers.nmt), tiers.nmt, withCache(tiers.llm))
	if err != nil {
		return nil, err
	}
	return translator.NewBaiduFallbackService(withCache(primary), primary, nmt)
}
