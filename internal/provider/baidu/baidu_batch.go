package baidu

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

var (
	_ translation.BatchTranslationService = (*BaiduTranslator)(nil)
	_ translation.BatchTranslationService = (*BaiduLLMTranslator)(nil)
	_ translation.TextTranslationService  = (*BaiduTranslator)(nil)
	_ translation.TextTranslationService  = (*BaiduLLMTranslator)(nil)
)

func (b *BaiduTranslator) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateBaiduBatch(ctx, b, texts, sl, tl, model)
}

func (b *BaiduLLMTranslator) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateBaiduBatch(ctx, b, texts, sl, tl, model)
}

// translateBaiduBatch 保留百度的换行聚合；失败整批返回，不再拆成单条重试。
func translateBaiduBatch(ctx context.Context, service translation.TextTranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	response, err := service.TranslateText(ctx, strings.Join(texts, "\n"), sl, tl, model)
	if errors.Is(err, errInvalidBaiduResult) {
		return nil, fmt.Errorf("%w: %w", translation.ErrBatchResult, err)
	}
	if err == nil && len(texts) == 1 {
		response, err = translation.NormalizeTextResult(response, texts[0])
	}
	if err == nil {
		err = translation.ValidateBatchResult(response, len(texts))
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}
