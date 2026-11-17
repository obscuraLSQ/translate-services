package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

// 只实现单条接口，避免测试误走原生批量分支。
type singleOnlyProvider struct {
	fn        func(context.Context, string, string, string, []string, string) (*translation.Response, error)
	translate func(context.Context, string, string, string, []string) (*translation.Response, error)
}

func (p *singleOnlyProvider) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	if p.translate != nil {
		return p.translate(ctx, q, sl, tl, dt)
	}
	return p.TranslateWithModel(ctx, q, sl, tl, dt, "")
}
func (p *singleOnlyProvider) TranslateWithModel(ctx context.Context, q, sl, tl string, dt []string, model string) (*translation.Response, error) {
	return p.fn(ctx, q, sl, tl, dt, model)
}
func (*singleOnlyProvider) GetName() string   { return "single-only" }
func (*singleOnlyProvider) IsAvailable() bool { return true }

type nativeBatchProvider struct {
	*singleOnlyProvider
	batch func([]string) (*translation.BatchResult, error)
}

func (p *nativeBatchProvider) TranslateBatch(_ context.Context, texts []string, _, _, _ string) (*translation.BatchResult, error) {
	return p.batch(texts)
}

func TestBatchSequentialPreservesNodesAndOptions(t *testing.T) {
	texts := []string{"first\nsecond", "third", "third"}
	var calls []string
	fixture := batchResponse("第一行", "第二行")
	p := &singleOnlyProvider{fn: func(ctx context.Context, q, sl, tl string, dt []string, model string) (*translation.Response, error) {
		if ctx == nil || sl != "auto" || tl != "zh" || model != "model" || !reflect.DeepEqual(dt, []string{"t"}) {
			t.Fatalf("options: ctx=%v sl=%s tl=%s dt=%v model=%s", ctx, sl, tl, dt, model)
		}
		calls = append(calls, q)
		if len(calls) == 1 {
			return fixture, nil
		}
		return batchResponse("第三行"), nil
	}}
	response, err := TranslateBatch(nil, p, texts, "auto", "zh", "model")
	if err != nil || !reflect.DeepEqual(calls, texts) {
		t.Fatalf("calls=%v err=%v", calls, err)
	}
	if response.SourceLang != "en" || len(response.Segments) != 3 || response.Segments[0].Text != "第一行\n第二行" {
		t.Fatalf("response=%+v", response)
	}
	for i, sentence := range response.Segments {
		if sentence.Original != texts[i] {
			t.Fatalf("node %d original=%q", i, sentence.Original)
		}
	}
	if len(fixture.Sentences) != 2 || fixture.Sentences[0].Orig != "" {
		t.Fatal("provider response mutated")
	}
}

func TestBatchSequentialStopsWithoutPartialResults(t *testing.T) {
	want := errors.New("provider unavailable")
	for _, failure := range []string{"error", "nil", "no_sentences", "empty_part", "cancel"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			p := &singleOnlyProvider{fn: func(context.Context, string, string, string, []string, string) (*translation.Response, error) {
				calls++
				if calls == 1 {
					if failure == "cancel" {
						cancel()
					}
					return batchResponse("first"), nil
				}
				switch failure {
				case "error":
					return nil, want
				case "nil":
					return nil, nil
				case "no_sentences":
					return batchResponse(), nil
				default:
					return batchResponse("ok", " "), nil
				}
			}}
			response, err := TranslateBatch(ctx, p, []string{"one", "two", "three"}, "en", "zh", "")
			expectedErr, expectedCalls := translation.ErrBatchResult, 2
			if failure == "error" {
				expectedErr = want
			} else if failure == "cancel" {
				expectedErr, expectedCalls = context.Canceled, 1
			}
			if response != nil || !errors.Is(err, expectedErr) || calls != expectedCalls {
				t.Fatalf("response=%v err=%v calls=%d", response, err, calls)
			}
		})
	}
}

func TestBatchNativeDispatchIsStrictAndNeverRetriesAsSingles(t *testing.T) {
	for _, scenario := range []string{"matching", "merged", "split", "empty", "error"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			want := errors.New("native failure")
			p := &nativeBatchProvider{
				singleOnlyProvider: &singleOnlyProvider{fn: func(context.Context, string, string, string, []string, string) (*translation.Response, error) {
					t.Fatal("native batches must not fall back to single calls")
					return nil, nil
				}},
				batch: func(texts []string) (*translation.BatchResult, error) {
					calls++
					if !reflect.DeepEqual(texts, []string{"one", "two"}) {
						t.Fatalf("texts=%v", texts)
					}
					switch scenario {
					case "merged":
						return neutralBatchResponse("merged"), nil
					case "split":
						return neutralBatchResponse("one", "two", "three"), nil
					case "empty":
						return neutralBatchResponse("one", " "), nil
					case "error":
						return nil, want
					default:
						return neutralBatchResponse("one", "two"), nil
					}
				},
			}
			response, err := TranslateBatch(context.Background(), p, []string{"one", "two"}, "en", "zh", "")
			if calls != 1 {
				t.Fatalf("calls=%d", calls)
			}
			if scenario == "matching" {
				if err != nil || len(response.Segments) != 2 {
					t.Fatalf("response=%v err=%v", response, err)
				}
			} else if scenario == "error" {
				if response != nil || !errors.Is(err, want) {
					t.Fatalf("response=%v err=%v", response, err)
				}
			} else if response != nil || !errors.Is(err, translation.ErrBatchResult) {
				t.Fatalf("response=%v err=%v", response, err)
			}
		})
	}
}

func TestBatchRejectsInvalidInputBeforeCallingProvider(t *testing.T) {
	p := &singleOnlyProvider{fn: func(context.Context, string, string, string, []string, string) (*translation.Response, error) {
		t.Fatal("invalid input must not reach provider")
		return nil, nil
	}}
	for _, texts := range [][]string{nil, {}, {"one", " \n"}} {
		if response, err := TranslateBatch(context.Background(), p, texts, "en", "zh", ""); response != nil || !errors.Is(err, translation.ErrBatchResult) {
			t.Fatalf("response=%v err=%v", response, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := TranslateBatch(ctx, p, []string{"one"}, "en", "zh", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestBatchSequentialMixedDetectedLanguages(t *testing.T) {
	for _, sl := range []string{"auto", ""} {
		p := &singleOnlyProvider{fn: func(_ context.Context, q, _, _ string, _ []string, _ string) (*translation.Response, error) {
			response := batchResponse("译文")
			response.Src = q
			return response, nil
		}}
		response, err := TranslateBatch(context.Background(), p, []string{"en", "es", "en"}, sl, "zh", "")
		if err != nil || response.SourceLang != "auto" {
			t.Fatalf("response=%+v err=%v", response, err)
		}
	}
}

func TestBatchSequentialUsesTranslateWhenModelIsAbsent(t *testing.T) {
	translateCalls, modelCalls := 0, 0
	p := &singleOnlyProvider{
		translate: func(_ context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
			translateCalls++
			if q != "one" || sl != "en" || tl != "zh" || !reflect.DeepEqual(dt, []string{"t"}) {
				t.Fatalf("single options: %q %q %q %v", q, sl, tl, dt)
			}
			return batchResponse("译文"), nil
		},
		fn: func(context.Context, string, string, string, []string, string) (*translation.Response, error) {
			modelCalls++
			return nil, errors.New("unexpected model call")
		},
	}
	if _, err := TranslateBatch(context.Background(), p, []string{"one"}, "en", "zh", ""); err != nil || translateCalls != 1 || modelCalls != 0 {
		t.Fatalf("translate=%d model=%d err=%v", translateCalls, modelCalls, err)
	}
}

func batchResponse(texts ...string) *translation.Response {
	response := &translation.Response{Src: "en"}
	for _, text := range texts {
		response.Sentences = append(response.Sentences, translation.Sentence{Trans: text})
	}
	return response
}

func neutralBatchResponse(texts ...string) *translation.BatchResult {
	result := &translation.BatchResult{SourceLang: "en"}
	for _, text := range texts {
		result.Segments = append(result.Segments, translation.Segment{Text: text})
	}
	return result
}

type neutralSingleProvider struct {
	*singleOnlyProvider
	calls []string
}

func (p *neutralSingleProvider) TranslateText(_ context.Context, q, sl, tl, model string) (*translation.BatchResult, error) {
	if sl != "auto" || tl != "zh" || model != "model" {
		return nil, errors.New("neutral single lost request options")
	}
	p.calls = append(p.calls, q)
	return neutralBatchResponse("第一行", "第二行"), nil
}

func TestBatchSequentialUsesNeutralSingleWithoutGoogleConversion(t *testing.T) {
	p := &neutralSingleProvider{singleOnlyProvider: &singleOnlyProvider{
		fn: func(context.Context, string, string, string, []string, string) (*translation.Response, error) {
			t.Fatal("neutral batch must not call Google single methods")
			return nil, nil
		},
	}}
	texts := []string{"first\nsecond", "third"}
	result, err := TranslateBatch(context.Background(), p, texts, "auto", "zh", "model")
	if err != nil || !reflect.DeepEqual(p.calls, texts) {
		t.Fatalf("calls=%v err=%v", p.calls, err)
	}
	for i, segment := range result.Segments {
		if segment.Original != texts[i] || segment.Text != "第一行\n第二行" {
			t.Fatalf("segment %d: %+v", i, segment)
		}
	}
}
