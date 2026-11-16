// Package translation defines provider-independent translation contracts and response types.
// It depends only on the standard library; providers, orchestration and HTTP code depend on it.
package translation

import "context"

// TranslationService translates one input, optionally selecting a provider model.
// dt selects response data (t=translation, rm=transliteration, bd=dictionary,
// qca=spelling, ex=examples). Providers report failures through error.
type TranslationService interface {
	Translate(ctx context.Context, q, sl, tl string, dt []string) (*Response, error)
	TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*Response, error)
	GetName() string
	IsAvailable() bool
}

// BatchTranslationService is optional. Success must contain one nonempty Sentence
// per input node in the same order. Implementations own upstream segmentation.
type BatchTranslationService interface {
	TranslateBatch(context.Context, []string, string, string, string) (*Response, error)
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
