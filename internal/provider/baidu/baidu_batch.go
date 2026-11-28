package baidu

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/obscuraLSQ/translate-services/internal/metrics"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

var (
	_ translation.TranslationService = (*BaiduTranslator)(nil)
	_ translation.TranslationService = (*BaiduLLMTranslator)(nil)
)

// textTranslationService is an internal Baidu capability for sending a prepared q.
// Common orchestration only sees the mandatory batch contract.
type textTranslationService interface {
	TranslateText(context.Context, string, string, string, string) (*translation.BatchResult, error)
}

func (b *BaiduTranslator) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateBaiduBatch(ctx, b, texts, sl, tl, model)
}

func (b *BaiduLLMTranslator) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateBaiduBatch(ctx, b, texts, sl, tl, model)
}

func (*BaiduTranslator) PrepareBatch(texts []string) ([]string, error) {
	return prepareBaiduBatch(texts)
}

func (*BaiduLLMTranslator) PrepareBatch(texts []string) ([]string, error) {
	return prepareBaiduBatch(texts)
}

func (*BaiduFallbackService) PrepareBatch(texts []string) ([]string, error) {
	return prepareBaiduBatch(texts)
}

func prepareBaiduBatch(texts []string) ([]string, error) {
	prepared := make([]string, len(texts))
	var nonempty []string
	for i, text := range texts {
		prepared[i] = NormalizeBatchText(text)
		if prepared[i] != "" {
			nonempty = append(nonempty, prepared[i])
		}
	}
	q := strings.Join(nonempty, "\n")
	if utf8.RuneCountInString(q) > MaxQueryChars || len(q) > MaxQueryBytes {
		return nil, fmt.Errorf("batch exceeds %d characters or %d bytes; reduce plugin batch size", MaxQueryChars, MaxQueryBytes)
	}
	return prepared, nil
}

// translateBaiduBatch 保留百度的换行聚合；失败整批返回，不再拆成单条重试。
func translateBaiduBatch(ctx context.Context, service textTranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	texts, err := prepareBaiduBatch(texts)
	if err != nil {
		return nil, err
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	response, err := service.TranslateText(ctx, strings.Join(texts, "\n"), sl, tl, model)
	if errors.Is(err, errInvalidBaiduResult) {
		metrics.ObserveInvalidResult(metrics.ServiceName(service, model))
		return nil, fmt.Errorf("%w: %w", translation.ErrBatchResult, err)
	}
	if err == nil && len(texts) == 1 {
		response, err = normalizeTextResult(response, texts[0])
	}
	if err == nil {
		err = translation.ValidateBatchResult(response, len(texts))
	}
	if err != nil {
		if errors.Is(err, translation.ErrBatchResult) {
			metrics.ObserveInvalidResult(metrics.ServiceName(service, model))
		}
		return nil, err
	}
	return response, nil
}

// normalizeTextResult joins upstream sentence splits for exactly one input node.
// Multi-node batches must retain their original structured boundaries.
func normalizeTextResult(result *translation.BatchResult, original string) (*translation.BatchResult, error) {
	if result == nil || len(result.Segments) <= 1 {
		return result, nil
	}
	if err := translation.ValidateBatchResult(result, len(result.Segments)); err != nil {
		return nil, err
	}
	parts := make([]string, len(result.Segments))
	for i, segment := range result.Segments {
		parts[i] = segment.Text
	}
	return &translation.BatchResult{
		SourceLang: result.SourceLang,
		Segments:   []translation.Segment{{Original: original, Text: strings.Join(parts, "\n")}},
	}, nil
}
