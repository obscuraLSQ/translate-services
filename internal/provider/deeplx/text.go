package deeplx

import (
	"context"
	"strings"

	"github.com/obscuraLSQ/translate-services/internal/langutil"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

var _ translation.TextTranslationService = (*GoogleTranslator)(nil)

// TranslateText maps DeepLX results directly into neutral text segments.
// Keep the existing original-text-on-failure behavior for compatibility.
func (g *GoogleTranslator) TranslateText(ctx context.Context, q, sl, tl, model string) (*translation.BatchResult, error) {
	var sources []string
	if sl != "" && !strings.EqualFold(sl, "auto") {
		sources = []string{sl}
	}
	var upstream *TranslationResult
	if model == "" {
		upstream = g.translator.TranslateWithContext(ctx, q, tl, sources...)
	} else {
		upstream = g.translator.TranslateWithModelContext(ctx, q, tl, model, sources...)
	}
	text := upstream.TranslatedText
	source := langutil.NormalizeLanguageCode(upstream.SourceLang)
	if !upstream.Success {
		text = q
		source = sl
		if source == "" || strings.EqualFold(source, "auto") {
			source = langutil.DetectLanguage(q, sl)
		}
	} else if source == "" {
		source = langutil.DetectLanguage(q, "")
	}
	return &translation.BatchResult{
		SourceLang: source,
		Segments:   []translation.Segment{{Original: q, Text: text}},
	}, nil
}
