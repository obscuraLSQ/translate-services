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
// 成功时每个输入节点对应一个 Sentence，顺序不变且译文非空；失败返回 error。
// 实现者自行处理上游协议与分段，不支持批量的服务由 TranslateBatch 顺序逐条调用。
type BatchTranslationService interface {
	TranslateBatch(context.Context, []string, string, string, string) (*translation.Response, error)
}

// SingleResponseNormalizer 是 provider 对 Google 单条路由的可选归一化能力。
// 百度可能把一个 q 拆成多个句子；单条请求没有节点归属歧义，可以合并。
type SingleResponseNormalizer interface {
	NormalizeSingleResponse(*translation.Response, string) (*translation.Response, error)
}

// NormalizeSingleResponse 将一个 q 的多个非空句子按上游顺序合并为一个句子。
// 逐条模式只在各节点内部合并；原生多节点批量仍由 ValidateBatchResponse 严格检查数量。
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

// TranslateBatch 优先调用可选批量能力，否则顺序逐条翻译；失败不返回部分结果。
// texts 不得包含空白节点；HTTP 层负责清洗、过滤空节点和限制总大小。
func TranslateBatch(ctx context.Context, service TranslationService, texts []string, sl, tl, model string) (*translation.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	var response *translation.Response
	var err error
	if batch, ok := service.(BatchTranslationService); ok {
		response, err = batch.TranslateBatch(ctx, texts, sl, tl, model)
	} else {
		response, err = translateBatchSequential(ctx, service, texts, sl, tl, model)
	}
	if err == nil {
		err = ValidateBatchResponse(response, len(texts))
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}

func validateBatchInput(ctx context.Context, texts []string) error {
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

func translateBatchSequential(ctx context.Context, service TranslationService, texts []string, sl, tl, model string) (*translation.Response, error) {
	result := &translation.Response{Sentences: make([]translation.Sentence, 0, len(texts))}
	for i, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var response *translation.Response
		var err error
		if model == "" {
			response, err = service.Translate(ctx, text, sl, tl, []string{"t"})
		} else {
			response, err = service.TranslateWithModel(ctx, text, sl, tl, []string{"t"}, model)
		}
		if err == nil {
			response, err = NormalizeSingleResponse(response, text)
		}
		if err == nil {
			err = ValidateBatchResponse(response, 1)
		}
		if err != nil {
			return nil, fmt.Errorf("batch segment %d: %w", i, err)
		}
		sentence := response.Sentences[0]
		sentence.Orig = text
		result.Sentences = append(result.Sentences, sentence)
		if i == 0 {
			result.Src = response.Src
		} else if result.Src != response.Src {
			// 当前批量响应只有公共源语言，不将首节点的检测结果冒充所有节点的语言。
			result.Src = ""
		}
	}
	if result.Src == "" {
		result.Src = sl
		if result.Src == "" {
			result.Src = "auto"
		}
	}
	return result, nil
}
