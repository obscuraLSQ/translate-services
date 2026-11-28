package service

import (
	"context"
	"errors"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"reflect"
	"testing"
)

type batchProvider struct {
	calls int
	fn    func(context.Context, []string, string, string, string) (*translation.BatchResult, error)
}

func (p *batchProvider) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	p.calls++
	return p.fn(ctx, texts, sl, tl, model)
}
func (*batchProvider) GetName() string   { return "test" }
func (*batchProvider) IsAvailable() bool { return true }

func TestBatchPreservesNodesAndOptions(t *testing.T) {
	texts := []string{"first", "second", "third", "third"}
	want := &translation.BatchResult{SourceLang: "en", Segments: []translation.Segment{{Text: "一"}, {Text: "二"}, {Text: "三"}, {Text: "三"}}}
	p := &batchProvider{fn: func(ctx context.Context, got []string, sl, tl, model string) (*translation.BatchResult, error) {
		if ctx == nil || !reflect.DeepEqual(got, texts) || sl != "en" || tl != "zh" || model != "nmt" {
			t.Fatalf("ctx=%v input=%v options=%s/%s/%s", ctx, got, sl, tl, model)
		}
		return want, nil
	}}
	got, err := TranslateBatch(nil, p, texts, "en", "zh", "nmt")
	if err != nil || got != want || p.calls != 1 {
		t.Fatalf("result=%v err=%v calls=%d", got, err, p.calls)
	}
}
func TestBatchRejectsInvalidInputBeforeProvider(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tt := range []struct {
		ctx   context.Context
		texts []string
	}{
		{context.Background(), nil}, {context.Background(), []string{"one", " "}}, {canceled, []string{"one"}},
	} {
		p := &batchProvider{}
		got, err := TranslateBatch(tt.ctx, p, tt.texts, "en", "zh", "")
		if got != nil || err == nil || p.calls != 0 {
			t.Fatalf("result=%v err=%v calls=%d", got, err, p.calls)
		}
	}
}
func TestBatchValidatesWholeResultWithoutRetryOrSplitting(t *testing.T) {
	upstreamErr := errors.New("upstream failure")
	result := func(texts ...string) *translation.BatchResult {
		r := &translation.BatchResult{}
		for _, text := range texts {
			r.Segments = append(r.Segments, translation.Segment{Text: text})
		}
		return r
	}
	for _, tt := range []struct {
		name   string
		texts  []string
		output *translation.BatchResult
		err    error
	}{
		{"merged", []string{"one", "two"}, result("一二"), nil},
		{"split", []string{"one", "two"}, result("一", "二", "三"), nil},
		{"blank", []string{"one", "two"}, result("一", " "), nil},
		{"nil", []string{"one", "two"}, nil, nil},
		{"empty", []string{"one", "two"}, result(), nil},
		{"single_split_is_provider_owned", []string{"one"}, result("一", "二"), nil},
		{"error", []string{"one", "two"}, result("一", "二"), upstreamErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &batchProvider{fn: func(_ context.Context, got []string, _, _, _ string) (*translation.BatchResult, error) {
				if !reflect.DeepEqual(got, tt.texts) {
					t.Fatalf("input split: %v", got)
				}
				return tt.output, tt.err
			}}
			got, err := TranslateBatch(context.Background(), p, tt.texts, "en", "zh", "")
			if got != nil || err == nil || p.calls != 1 {
				t.Fatalf("result=%v err=%v calls=%d", got, err, p.calls)
			}
			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Fatalf("lost upstream error: %v", err)
			}
			if tt.err == nil && !errors.Is(err, translation.ErrBatchResult) {
				t.Fatalf("invalid result error=%v", err)
			}
		})
	}
}
