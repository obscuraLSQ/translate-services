package baidu

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func TestBaiduBatchPreparationPreservesPositionsAndLimitsSubmittedText(t *testing.T) {
	for _, provider := range []translation.BatchPreparer{
		&BaiduTranslator{}, &BaiduLLMTranslator{}, &BaiduFallbackService{},
	} {
		original := []string{"<b>hello</b>\n  again &amp;", "<br>", " \n ", "world"}
		snapshot := append([]string(nil), original...)
		prepared, err := provider.PrepareBatch(original)
		want := []string{"hello again", "", "", "world"}
		if err != nil || !reflect.DeepEqual(prepared, want) || !reflect.DeepEqual(original, snapshot) {
			t.Fatalf("provider=%T prepared=%v err=%v original=%v", provider, prepared, err, original)
		}
		second, err := provider.PrepareBatch(prepared)
		if err != nil || !reflect.DeepEqual(second, want) {
			t.Fatalf("preparation is not idempotent: %v %v", second, err)
		}
		for _, test := range []struct {
			texts []string
			fail  bool
		}{
			{[]string{strings.Repeat("x", 2000)}, false},
			{[]string{strings.Repeat("x", 2001)}, true},
			{[]string{strings.Repeat("界", 2000)}, false},
			{[]string{strings.Repeat("😀", 1500)}, false},
			{[]string{strings.Repeat("😀", 1501)}, true},
			{[]string{strings.Repeat("x", 1000), strings.Repeat("x", 1000)}, true},
			{[]string{strings.Repeat("x", 1000), "<br>", strings.Repeat("x", 999)}, false},
			{[]string{strings.Repeat("<br>", 2001), "one"}, false},
		} {
			_, err := provider.PrepareBatch(test.texts)
			if (err != nil) != test.fail {
				t.Fatalf("provider=%T fail=%v err=%v", provider, test.fail, err)
			}
		}
	}
}

type batchTextRecorder struct {
	q     string
	calls int
}

func (p *batchTextRecorder) TranslateText(_ context.Context, q, _, _, _ string) (*translation.BatchResult, error) {
	p.q, p.calls = q, p.calls+1
	return &translation.BatchResult{
		SourceLang: "en", Segments: []translation.Segment{{Text: "一"}, {Text: "二"}},
	}, nil
}

func TestDirectBaiduBatchAppliesProviderPolicyBeforeUpstream(t *testing.T) {
	p := &batchTextRecorder{}
	result, err := translateBaiduBatch(context.Background(), p, []string{"<b>one</b>\n again", "two &amp;"}, "en", "zh", "")
	if err != nil || len(result.Segments) != 2 || p.q != "one again\ntwo" || p.calls != 1 {
		t.Fatalf("result=%v err=%v query=%q calls=%d", result, err, p.q, p.calls)
	}
	for _, texts := range [][]string{
		{strings.Repeat("x", 2001)}, {"one", "<br>"}, {"one", " "},
	} {
		_, err := translateBaiduBatch(context.Background(), p, texts, "en", "zh", "")
		if err == nil || p.calls != 1 {
			t.Fatalf("invalid input reached upstream: err=%v calls=%d", err, p.calls)
		}
	}
}
