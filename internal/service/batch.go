package service

import (
	"context"
	"fmt"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// TranslateBatch 优先调用可选批量能力，否则顺序逐条翻译；失败不返回部分结果。
// texts 不得包含空白节点；HTTP 层负责清洗、过滤空节点和限制总大小。
func TranslateBatch(ctx context.Context, service translation.TranslationService, texts []string, sl, tl, model string) (*translation.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	var response *translation.Response
	var err error
	if batch, ok := service.(translation.BatchTranslationService); ok {
		response, err = batch.TranslateBatch(ctx, texts, sl, tl, model)
	} else {
		response, err = translateBatchSequential(ctx, service, texts, sl, tl, model)
	}
	if err == nil {
		err = translation.ValidateBatchResponse(response, len(texts))
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}

func translateBatchSequential(ctx context.Context, service translation.TranslationService, texts []string, sl, tl, model string) (*translation.Response, error) {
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
			response, err = translation.NormalizeSingleResponse(response, text)
		}
		if err == nil {
			err = translation.ValidateBatchResponse(response, 1)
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
