package translation

import (
	"fmt"
	"strings"
)

// BatchResult is a protocol-independent ordered translation result.
// It carries no Google response fields or KISS HTTP envelope.
type BatchResult struct {
	SourceLang string    `json:"source_lang"`
	Segments   []Segment `json:"segments"`
}

type Segment struct {
	Original string `json:"original"`
	Text     string `json:"text"`
}

func CloneBatchResult(result *BatchResult) *BatchResult {
	if result == nil {
		return nil
	}
	copy := *result
	copy.Segments = append([]Segment(nil), result.Segments...)
	return &copy
}

func ValidateBatchResult(result *BatchResult, count int) error {
	if result == nil {
		return fmt.Errorf("%w: 空响应", ErrBatchResult)
	}
	if len(result.Segments) != count {
		return fmt.Errorf("%w: expected %d segments, got %d", ErrBatchResult, count, len(result.Segments))
	}
	for i, segment := range result.Segments {
		if strings.TrimSpace(segment.Text) == "" {
			return fmt.Errorf("%w: empty translation at index %d", ErrBatchResult, i)
		}
	}
	return nil
}

// NormalizeTextResult joins upstream sentence splits for exactly one input node.
// Multi-node batches must retain their original structured boundaries.
func NormalizeTextResult(result *BatchResult, original string) (*BatchResult, error) {
	if result == nil || len(result.Segments) <= 1 {
		return result, nil
	}
	if err := ValidateBatchResult(result, len(result.Segments)); err != nil {
		return nil, err
	}
	parts := make([]string, len(result.Segments))
	for i, segment := range result.Segments {
		parts[i] = segment.Text
	}
	return &BatchResult{
		SourceLang: result.SourceLang,
		Segments:   []Segment{{Original: original, Text: strings.Join(parts, "\n")}},
	}, nil
}
