package translation

import (
	"context"
	"fmt"
	"strings"
)

// NormalizeSingleResponse 将一个 q 的多个非空句子按上游顺序合并为一个句子。
// 逐条模式只在各节点内部合并；原生多节点批量仍由 ValidateBatchResponse 严格检查数量。
func NormalizeSingleResponse(response *Response, original string) (*Response, error) {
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
	joined.Sentences = []Sentence{sentence}
	return &joined, nil
}

// ValidateBatchResponse 只接受完整的结构化分段，不猜测译文中的换行边界。
func ValidateBatchResponse(response *Response, count int) error {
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

// ValidateBatchInput checks cancellation and nonempty input nodes before provider calls.
func ValidateBatchInput(ctx context.Context, texts []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(texts) == 0 {
		return fmt.Errorf("%w: no input segments", ErrBatchResult)
	}
	for i, text := range texts {
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("%w: empty input at index %d", ErrBatchResult, i)
		}
	}
	return nil
}
