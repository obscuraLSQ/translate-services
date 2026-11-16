package translator

import "github.com/XgzK/translate-services/internal/translation"

// Temporary compatibility aliases during provider-package migration.
// New code should depend directly on internal/translation.
type TranslationService = translation.TranslationService
type BatchTranslationService = translation.BatchTranslationService
type SingleResponseNormalizer = translation.SingleResponseNormalizer
type CacheKeyVariantProvider = translation.CacheKeyVariantProvider
type CacheKeyVariant = translation.CacheKeyVariant
