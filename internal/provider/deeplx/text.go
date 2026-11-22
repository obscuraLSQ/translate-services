package deeplx

import (
	"context"

	"github.com/obscuraLSQ/translate-services/internal/langutil"
	"github.com/obscuraLSQ/translate-services/internal/translation"
)

var _ translation.TextTranslationService = (*GoogleTranslator)(nil)

// TranslateText maps successful DeepLX results directly into neutral segments.
// Provider failures are returned so batch validation and fallback can handle them.
func (g *GoogleTranslator) TranslateText(ctx context.Context, q, sl, tl, model string) (*translation.BatchResult, error) {
	fn := func(ctx context.Context, text, targetLang string, sourceLang ...string) *TranslationResult {
		if model == "" {
			return g.translator.TranslateWithContext(ctx, text, targetLang, sourceLang...)
		}
		return g.translator.TranslateWithModelContext(ctx, text, targetLang, model, sourceLang...)
	}
	upstream, err := g.translateResult(ctx, q, sl, tl, fn)
	if err != nil {
		return nil, err
	}
	text := upstream.TranslatedText
	source := langutil.NormalizeLanguageCode(upstream.SourceLang)
	if source == "" {
		source = langutil.DetectLanguage(q, "")
	}
	return &translation.BatchResult{
		SourceLang: source,
		Segments:   []translation.Segment{{Original: q, Text: text}},
	}, nil
}
