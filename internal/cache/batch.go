package cache

import (
	"context"
	"encoding/json"

	"github.com/obscuraLSQ/translate-services/internal/logging"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// PrepareBatch forwards provider policy without reading or writing cache entries.
func (c *CachedTranslationService) PrepareBatch(texts []string) ([]string, error) {
	return translationservice.PrepareBatch(c.service, texts)
}

// TranslateBatch 使用独立命名空间保存完整分段，避免单条缓存扁平化结果。
func (c *CachedTranslationService) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	if !c.enabled || c.cache == nil {
		return translationservice.TranslateBatch(ctx, c.service, texts, sl, tl, model)
	}
	identity, _ := json.Marshal([]any{"batch", texts, sl, tl, model})
	return withFlight(c, c.batchFlights, translation.CloneBatchResult, ctx, string(identity), c.MetricsService(model), func() (*translation.BatchResult, func(), error) {
		return c.translateBatchCached(ctx, texts, sl, tl, model)
	})
}

func (c *CachedTranslationService) translateBatchCached(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, func(), error) {
	// JSON 数组保留文本边界；模型、语言和 provider 继续隔离。
	encoded, err := json.Marshal(texts)
	if err != nil {
		return nil, nil, err
	}
	key := c.keyGenerator.Generate("batch-v2-"+c.service.GetName(), string(encoded), sl, tl, model)
	if data, err := c.cache.Get(ctx, key); err == nil && len(data) > 0 {
		var response translation.BatchResult
		if json.Unmarshal(data, &response) == nil && translation.ValidateBatchResult(&response, len(texts)) == nil {
			c.cacheResult(ctx, true, "batch", model)
			return &response, nil, nil
		}
	}
	c.cacheResult(ctx, false, "batch", model)
	response, err := translationservice.TranslateBatch(ctx, c.service, texts, sl, tl, model)
	if err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(response)
	if err != nil {
		return response, nil, nil
	}
	return response, func() {
		writeCtx, cancel := context.WithTimeout(logging.FromContext(ctx, c.logger).WithContext(context.Background()), c.writeTimeout)
		defer cancel()
		if err := c.cache.Set(writeCtx, key, data, c.ttl); err != nil {
			logging.ErrorFields(logging.FromContext(writeCtx, c.logger).Warn(), err).Msg("batch cache write failed")
		}
	}, nil
}
