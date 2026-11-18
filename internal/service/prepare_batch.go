package service

import (
	"fmt"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// PrepareBatch leaves node text unchanged unless the provider supplies preparation.
// Copy input so a preparer cannot overwrite the originals needed for local responses.
func PrepareBatch(service translation.TranslationService, texts []string) ([]string, error) {
	prepared := append([]string(nil), texts...)
	if preparer, ok := service.(translation.BatchPreparer); ok {
		var err error
		prepared, err = preparer.PrepareBatch(prepared)
		if err != nil {
			return nil, err
		}
		if len(prepared) != len(texts) {
			return nil, fmt.Errorf("%w: batch preparation changed node count", translation.ErrBatchResult)
		}
	}
	return prepared, nil
}
