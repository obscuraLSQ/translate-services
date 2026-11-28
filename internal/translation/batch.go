package translation

import (
	"context"
	"fmt"
	"strings"
)

// ValidateBatchInput checks cancellation and nonempty input nodes before provider calls.
func ValidateBatchInput(ctx context.Context, texts []string) error {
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
