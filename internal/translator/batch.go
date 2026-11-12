package translator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/XgzK/translate-services/internal/translation"
)

// ErrBatchResult 表示本批结果无法按位置安全回填，不表示额度耗尽。
var ErrBatchResult = errors.New("invalid batch translation result")

// BatchTranslationService 是可选能力，单条接口仍由 TranslationService 提供。
type BatchTranslationService interface {
	TranslateBatch(context.Context, []string, string, string, string) (*translation.Response, error)
}

// SingleResponseNormalizer 是 provider 对 Google 单条路由的可选归一化能力。
// 百度可能把一个 q 拆成多个句子；单条请求没有节点归属歧义，可以合并。
type SingleResponseNormalizer interface {
	NormalizeSingleResponse(*translation.Response, string) (*translation.Response, error)
}

// NormalizeSingleResponse 将一个 q 的多个非空句子按上游顺序合并为一个句子。
// 多节点批量不会调用此函数，因此仍由 ValidateBatchResponse 严格检查数量。
func NormalizeSingleResponse(response *translation.Response, original string) (*translation.Response, error) {
	if response == nil || len(response.Sentences) <= 1 {
		return response, nil
	}
	parts := make([]string, len(response.Sentences))
	for i, sentence := range response.Sentences {
		if strings.TrimSpace(sentence.Trans) == "" {
			return nil, fmt.Errorf("%w: empty translation at index %d", ErrBatchResult, i)
		}
		parts[i] = sentence.Trans
	}
	joined := *response
	sentence := response.Sentences[0]
	sentence.Orig = original
	sentence.Trans = strings.Join(parts, "\n")
	joined.Sentences = []translation.Sentence{sentence}
	return &joined, nil
}

// NormalizeBatchText 将一个节点规范化为一行，沿用百度的纯文本清洗规则。
func NormalizeBatchText(text string) string {
	return strings.Join(strings.Fields(cleanBaiduText(text)), " ")
}

// ValidateBatchResponse 只接受完整的结构化分段，不猜测译文中的换行边界。
func ValidateBatchResponse(response *translation.Response, count int) error {
	if response == nil {
		return fmt.Errorf("%w: 空响应", ErrBatchResult)
	}
	if len(response.Sentences) != count {
		return fmt.Errorf("%w: expected %d segments, got %d", ErrBatchResult, count, len(response.Sentences))
	}
	for i, sentence := range response.Sentences {
		if strings.TrimSpace(sentence.Trans) == "" {
			return fmt.Errorf("%w: empty translation at index %d", ErrBatchResult, i)
		}
	}
	return nil
}

// TranslateBatch 调用可选批量能力；叶子结果只在一个待译节点时合并非空译文，多节点严格校验数量。
// texts 必须是非空、已规范化的单行文本；HTTP 层负责过滤空节点和限制总大小。
func TranslateBatch(ctx context.Context, service TranslationService, texts []string, sl, tl, model string) (*translation.Response, error) {
	var response *translation.Response
	var err error
	if batch, ok := service.(BatchTranslationService); ok {
		response, err = batch.TranslateBatch(ctx, texts, sl, tl, model)
	} else {
		response, err = service.TranslateWithModel(ctx, strings.Join(texts, "\n"), sl, tl, []string{"t"}, model)
		if err == nil && len(texts) == 1 && response != nil && len(response.Sentences) > 1 {
			response, err = NormalizeSingleResponse(response, texts[0])
		}
	}
	if errors.Is(err, errInvalidBaiduResult) {
		// 适配器会提前拒绝空 trans_result/空译文，批量路径仍应整批降级。
		err = fmt.Errorf("%w: %v", ErrBatchResult, err)
	}
	if err == nil {
		err = ValidateBatchResponse(response, len(texts))
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}
