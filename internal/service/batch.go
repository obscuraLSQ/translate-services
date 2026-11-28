package service

import (
	"context"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// TranslateBatch validates the common contract. Providers own request aggregation.
func TranslateBatch(ctx context.Context, provider translation.TranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	result, err := provider.TranslateBatch(ctx, texts, sl, tl, model)
	if err != nil {
		return nil, err
	}
	if err := translation.ValidateBatchResult(result, len(texts)); err != nil {
		return nil, err
	}
	return result, nil
}
