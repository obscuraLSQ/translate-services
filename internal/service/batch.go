package service

import (
	"context"
	"fmt"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// TranslateBatch 优先调用可选批量能力，否则顺序逐条翻译；失败不返回部分结果。
// texts 不得包含空白节点；HTTP 层通过可选 BatchPreparer 使用厂商策略，再过滤空节点。
func TranslateBatch(ctx context.Context, service translation.TranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := translation.ValidateBatchInput(ctx, texts); err != nil {
		return nil, err
	}
	var response *translation.BatchResult
	var err error
	if batch, ok := service.(translation.BatchTranslationService); ok {
		response, err = batch.TranslateBatch(ctx, texts, sl, tl, model)
	} else {
		response, err = translateBatchSequential(ctx, service, texts, sl, tl, model)
	}
	if err == nil {
		err = translation.ValidateBatchResult(response, len(texts))
	}
	if err != nil {
		return nil, err
	}
	return response, nil
}

func translateBatchSequential(ctx context.Context, service translation.TranslationService, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	result := &translation.BatchResult{Segments: make([]translation.Segment, 0, len(texts))}
	for i, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var response *translation.BatchResult
		var err error
		if textService, ok := service.(translation.TextTranslationService); ok {
			response, err = textService.TranslateText(ctx, text, sl, tl, model)
		} else {
			// Compatibility for existing providers that only expose Google single results.
			var legacy *translation.Response
			if model == "" {
				legacy, err = service.Translate(ctx, text, sl, tl, []string{"t"})
			} else {
				legacy, err = service.TranslateWithModel(ctx, text, sl, tl, []string{"t"}, model)
			}
			response = resultFromSingleResponse(legacy)
		}
		if err == nil {
			response, err = translation.NormalizeTextResult(response, text)
		}
		if err == nil {
			err = translation.ValidateBatchResult(response, 1)
		}
		if err != nil {
			return nil, fmt.Errorf("batch segment %d: %w", i, err)
		}
		sentence := response.Segments[0]
		sentence.Original = text
		result.Segments = append(result.Segments, sentence)
		if i == 0 {
			result.SourceLang = response.SourceLang
		} else if result.SourceLang != response.SourceLang {
			// 当前批量响应只有公共源语言，不将首节点的检测结果冒充所有节点的语言。
			result.SourceLang = ""
		}
	}
	if result.SourceLang == "" {
		result.SourceLang = sl
		if result.SourceLang == "" {
			result.SourceLang = "auto"
		}
	}
	return result, nil
}

// resultFromSingleResponse is limited to legacy single-only provider compatibility.
func resultFromSingleResponse(response *translation.Response) *translation.BatchResult {
	if response == nil {
		return nil
	}
	result := &translation.BatchResult{SourceLang: response.Src, Segments: make([]translation.Segment, len(response.Sentences))}
	for i, sentence := range response.Sentences {
		result.Segments[i] = translation.Segment{Original: sentence.Orig, Text: sentence.Trans}
	}
	return result
}
