package translator

import (
	"context"

	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// Temporary compatibility entry points during the package migration.
// New callers use internal/translation contracts and internal/service orchestration.
var ErrBatchResult = translation.ErrBatchResult

func NormalizeSingleResponse(response *translation.Response, original string) (*translation.Response, error) {
	return translation.NormalizeSingleResponse(response, original)
}

func ValidateBatchResponse(response *translation.Response, count int) error {
	return translation.ValidateBatchResponse(response, count)
}

func TranslateBatch(ctx context.Context, service TranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translationservice.TranslateBatch(ctx, service, texts, sl, tl, model)
}

// NormalizeBatchText 将一个节点规范化为一行，沿用百度的纯文本清洗规则。
func NormalizeBatchText(text string) string {
	return baidu.NormalizeBatchText(text)
}
