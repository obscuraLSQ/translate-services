// Package translation defines provider-independent translation contracts and response types.
// It depends only on the standard library; providers, orchestration and HTTP code depend on it.
package translation

import "context"

// TranslationService is the protocol-independent provider contract.
// A single input is a one-element batch. Providers own upstream request details.
// Success contains one nonempty Segment per input node in the same order.
type TranslationService interface {
	TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*BatchResult, error)
	GetName() string
	IsAvailable() bool
}

// BatchPreparer optionally applies provider-specific cleaning and input limits.
// It must preserve node count/order; blank output nodes are returned locally by HTTP.
// Preparation must be deterministic and idempotent, without upstream calls.
type BatchPreparer interface {
	PrepareBatch([]string) ([]string, error)
}
