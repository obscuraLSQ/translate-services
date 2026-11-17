package cache

import (
	"context"
	"encoding/json"

	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// TranslateBatch 使用独立命名空间保存完整分段，避免单条缓存扁平化结果。
func (c *CachedTranslationService) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.Response, error) {
	if !c.enabled || c.cache == nil {
		return translationservice.TranslateBatch(ctx, c.service, texts, sl, tl, model)
	}
	identity, _ := json.Marshal([]any{"batch", texts, sl, tl, model})
	return c.withCacheFlight(ctx, string(identity), func() (*translation.Response, func(), error) {
		return c.translateBatchCached(ctx, texts, sl, tl, model)
	})
}

func (c *CachedTranslationService) translateBatchCached(ctx context.Context, texts []string, sl, tl, model string) (*translation.Response, func(), error) {
	// JSON 数组保留文本边界；模型、语言和 provider 继续隔离。
	encoded, err := json.Marshal(texts)
	if err != nil {
		return nil, nil, err
	}
	key := c.keyGenerator.Generate("batch-v1-"+c.service.GetName(), string(encoded), sl, tl, model)
	if data, err := c.cache.Get(ctx, key); err == nil && len(data) > 0 {
		var response translation.Response
		if json.Unmarshal(data, &response) == nil && translation.ValidateBatchResponse(&response, len(texts)) == nil {
			return &response, nil, nil
		}
	}
	response, err := translationservice.TranslateBatch(ctx, c.service, texts, sl, tl, model)
	if err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(response)
	if err != nil {
		return response, nil, nil
	}
	return response, func() {
		writeCtx, cancel := context.WithTimeout(context.Background(), c.writeTimeout)
		defer cancel()
		if err := c.cache.Set(writeCtx, key, data, c.ttl); err != nil {
			c.logWarn().Err(err).Msg("batch cache write failed")
		}
	}, nil
}
