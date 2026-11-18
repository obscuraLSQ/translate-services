// Package translation defines provider-independent translation contracts and response types.
// It depends only on the standard library; providers, orchestration and HTTP code depend on it.
package translation

import "context"

// TranslationService is the existing Google-compatible single-input contract.
// Neutral text/batch capabilities below avoid this response shape for KISS requests.
// dt selects response data (t=translation, rm=transliteration, bd=dictionary,
// qca=spelling, ex=examples). Providers report failures through error.
type TranslationService interface {
	Translate(ctx context.Context, q, sl, tl string, dt []string) (*Response, error)
	TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*Response, error)
	GetName() string
	IsAvailable() bool
}

// BatchTranslationService is optional. Success must contain one nonempty Segment
// per input node in the same order. Implementations own upstream segmentation.
type BatchTranslationService interface {
	TranslateBatch(context.Context, []string, string, string, string) (*BatchResult, error)
}

// BatchPreparer optionally applies provider-specific cleaning and input limits.
// It must preserve node count/order; blank output nodes are returned locally by HTTP.
// Preparation must be deterministic and idempotent, without upstream calls.
type BatchPreparer interface {
	PrepareBatch([]string) ([]string, error)
}

// TextTranslationService exposes one input without a Google response conversion.
// Sentence splitting is allowed; callers normalize within this input node.
type TextTranslationService interface {
	TranslateText(context.Context, string, string, string, string) (*BatchResult, error)
}

// SingleResponseNormalizer optionally normalizes the response for one original input.
type SingleResponseNormalizer interface {
	NormalizeSingleResponse(*Response, string) (*Response, error)
}

// CacheKeyVariantProvider optionally supplies equivalent cache lookup identities.
// Providers own text/language normalization; cache implementations only consume the variants.
type CacheKeyVariantProvider interface {
	CacheKeyVariants(q, sl, tl, model string) []CacheKeyVariant
}

type CacheKeyVariant struct {
	Text       string
	SourceLang string
	TargetLang string
	Model      string
}
