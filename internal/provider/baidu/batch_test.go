package baidu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	translationservice "github.com/obscuraLSQ/translate-services/internal/service"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

func batchResponse(texts ...string) *translation.Response {
	response := &translation.Response{Src: "en"}
	for _, text := range texts {
		response.Sentences = append(response.Sentences, translation.Sentence{Trans: text})
	}
	return response
}

// 百度降级夹具显式提供聚合能力，保留一次上游调用的数量校验语义。
func (p *fallbackTestProvider) TranslateBatch(ctx context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	return translateBaiduBatch(ctx, p, texts, sl, tl, model)
}

func TestBatchSingleNodeJoinsOnlyNonemptyTranslations(t *testing.T) {
	for _, test := range []struct {
		name   string
		texts  []string
		result *translation.Response
		want   string
		fail   bool
	}{
		{"single_split", []string{"one sentence. Another sentence."}, batchResponse("一句。", "另一句。"), "一句。\n另一句。", false},
		{"single_three_parts", []string{"one"}, batchResponse("一", "二", "三"), "一\n二\n三", false},
		{"single_matching", []string{"one"}, batchResponse("一"), "一", false},
		{"single_empty_part", []string{"one"}, batchResponse("一", " \n"), "", true},
		{"single_no_parts", []string{"one"}, batchResponse(), "", true},
		{"single_nil", []string{"one"}, nil, "", true},
		{"multiple_split", []string{"one", "two"}, batchResponse("一", "二", "三"), "", true},
		{"multiple_merged", []string{"one", "two"}, batchResponse("一二"), "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			originalCount := 0
			if test.result != nil {
				originalCount = len(test.result.Sentences)
			}
			p := &fallbackTestProvider{fn: func() (*translation.Response, error) { return test.result, nil }}
			response, err := translationservice.TranslateBatch(context.Background(), p, test.texts, "en", "zh", "llm")
			if test.fail {
				if response != nil || !errors.Is(err, translation.ErrBatchResult) {
					t.Fatalf("response=%v err=%v", response, err)
				}
				return
			}
			if err != nil || len(response.Segments) != 1 || response.Segments[0].Text != test.want || response.SourceLang != "en" {
				t.Fatalf("response=%v err=%v", response, err)
			}
			if originalCount > 1 && (response.Segments[0].Original != test.texts[0] || len(test.result.Sentences) != originalCount || test.result.Sentences[0].Trans == test.want) {
				t.Fatal("joined result must keep the input node and leave the provider response unchanged")
			}
			if p.callCount() != 1 {
				t.Fatal("joining must not retry")
			}
		})
	}
}

func TestNormalizeSingleResponseKeepsOriginalResponseUnchanged(t *testing.T) {
	response := batchResponse("第一", "第二")
	joined, err := translation.NormalizeSingleResponse(response, "original")
	if err != nil || len(joined.Sentences) != 1 || joined.Sentences[0].Orig != "original" || joined.Sentences[0].Trans != "第一\n第二" {
		t.Fatalf("joined=%v err=%v", joined, err)
	}
	if len(response.Sentences) != 2 || response.Sentences[0].Trans != "第一" || response.Sentences[1].Trans != "第二" {
		t.Fatal("normalization mutated the provider response")
	}
}

func TestBatchSingleNodeMonthlyProbe(t *testing.T) {
	for _, tier := range []string{"text", "nmt"} {
		for _, empty := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/empty=%t", tier, empty), func(t *testing.T) {
				result := batchResponse("一", "二")
				if empty {
					result.Sentences[1].Trans = " "
				}
				primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, errors.New("cached primary must not be used") }}
				probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return result, nil }}
				fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("兜底"), nil }}
				service, err := NewBaiduFallbackService(primary, probe, fallback)
				if tier == "nmt" {
					service, err = NewBaiduNMTFallbackService(primary, probe, fallback)
				}
				if err != nil {
					t.Fatal(err)
				}
				now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
				service.now = func() time.Time { return now }
				service.exhausted, service.nextProbe = true, now
				response, err := translationservice.TranslateBatch(context.Background(), service, []string{"one"}, "en", "zh", "")
				if err != nil || response == nil || service.exhausted != empty || service.probing || probe.callCount() != 1 || primary.callCount() != 0 {
					t.Fatalf("response=%v err=%v exhausted=%v probing=%v", response, err, service.exhausted, service.probing)
				}
				if empty {
					if fallback.callCount() != 1 || response.Segments[0].Text != "兜底" || !service.nextProbe.Equal(now) {
						t.Fatal("invalid probe must fall back and remain eligible")
					}
				} else if fallback.callCount() != 0 || response.Segments[0].Text != "一\n二" || !service.nextProbe.IsZero() {
					t.Fatal("valid joined first probe must restore this tier without fallback")
				}
			})
		}
	}
}

func TestBatchSingleNodeLLMFallbackJoinsWithoutRetry(t *testing.T) {
	text := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse(), nil }}
	nmt := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse(" "), nil }}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("一", "二"), nil }}
	nmtTier, err := NewBaiduNMTFallbackService(nmt, nmt, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := NewBaiduFallbackService(text, text, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	response, err := translationservice.TranslateBatch(context.Background(), chain, []string{"one"}, "en", "zh", "")
	if err != nil || len(response.Segments) != 1 || response.Segments[0].Text != "一\n二" {
		t.Fatalf("response=%v err=%v", response, err)
	}
	if text.callCount() != 1 || nmt.callCount() != 1 || llm.callCount() != 1 || chain.exhausted || nmtTier.exhausted {
		t.Fatal("invalid results must advance this batch once without exhausting quotas")
	}
}

func TestBatchFallbackValidatesEveryTier(t *testing.T) {
	for _, test := range []struct {
		name    string
		results []*translation.Response
		calls   []int
		want    string
		fail    bool
	}{
		{"text_success", []*translation.Response{batchResponse("text1", "text2"), nil, nil}, []int{1, 0, 0}, "text1", false},
		{"text_merged", []*translation.Response{batchResponse("merged"), batchResponse("nmt1", "nmt2"), nil}, []int{1, 1, 0}, "nmt1", false},
		{"nmt_split", []*translation.Response{batchResponse("merged"), batchResponse("a", "b", "c"), batchResponse("llm1", "llm2")}, []int{1, 1, 1}, "llm1", false},
		{"empty_translation", []*translation.Response{batchResponse("text1", " "), batchResponse("nmt1", "nmt2"), nil}, []int{1, 1, 0}, "nmt1", false},
		{"all_invalid", []*translation.Response{nil, batchResponse("merged"), batchResponse("merged")}, []int{1, 1, 1}, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			providers := make([]*fallbackTestProvider, 3)
			for i, result := range test.results {
				providers[i] = &fallbackTestProvider{fn: func() (*translation.Response, error) { return result, nil }}
			}
			nmt, err := NewBaiduNMTFallbackService(providers[1], providers[1], providers[2])
			if err != nil {
				t.Fatal(err)
			}
			chain, err := NewBaiduFallbackService(providers[0], providers[0], nmt)
			if err != nil {
				t.Fatal(err)
			}
			response, err := translationservice.TranslateBatch(context.Background(), chain, []string{"one", "two"}, "en", "zh", "override")
			if test.fail {
				if response != nil || !errors.Is(err, translation.ErrBatchResult) {
					t.Fatalf("response=%v err=%v", response, err)
				}
			} else if err != nil || response.Segments[0].Text != test.want {
				t.Fatalf("response=%v err=%v", response, err)
			}
			for i, want := range test.calls {
				if providers[i].callCount() != want {
					t.Fatalf("tier %d calls=%d want=%d", i, providers[i].callCount(), want)
				}
			}
			if chain.exhausted || nmt.exhausted {
				t.Fatal("invalid segmentation must not exhaust quota")
			}
			// A later batch still starts at text; prior mismatches do not trip its circuit.
			providers[0].fn = func() (*translation.Response, error) { return batchResponse("recovered1", "recovered2"), nil }
			response, err = translationservice.TranslateBatch(context.Background(), chain, []string{"one", "two"}, "en", "zh", "")
			if err != nil || response.Segments[0].Text != "recovered1" {
				t.Fatalf("response=%v err=%v", response, err)
			}
		})
	}
}

func TestBatchMonthlyProbeOnlyClearsAfterFirstValidResult(t *testing.T) {
	for _, tier := range []string{"text", "nmt"} {
		for _, test := range []struct {
			name   string
			result *translation.Response
			clears bool
		}{
			{"matching", batchResponse("probe1", "probe2"), true},
			{"merged", batchResponse("merged"), false},
			{"split", batchResponse("a", "b", "c"), false},
			{"empty", batchResponse("a", " "), false},
			{"nil", nil, false},
		} {
			t.Run(tier+"/"+test.name, func(t *testing.T) {
				now := time.Date(2026, 11, 30, 23, 59, 0, 0, time.FixedZone("CST", 8*60*60))
				cached := &fallbackTestProvider{fn: func() (*translation.Response, error) {
					return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
				}}
				probe := &fallbackTestProvider{fn: func() (*translation.Response, error) {
					requireCircuitMetric(t, "quota_probe_in_progress", 1)
					return test.result, nil
				}}
				fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("fallback1", "fallback2"), nil }}
				var service *BaiduFallbackService
				var err error
				if tier == "nmt" {
					service, err = NewBaiduNMTFallbackService(cached, probe, fallback)
				} else {
					service, err = NewBaiduFallbackService(cached, probe, fallback)
				}
				if err != nil {
					t.Fatal(err)
				}
				service.now = func() time.Time { return now }
				// Trip the real circuit, then make the cached result apparently healthy.
				_, err = translationservice.TranslateBatch(context.Background(), service, []string{"one", "two"}, "en", "zh", "")
				if err != nil || !service.exhausted {
					t.Fatalf("expected quota circuit: %v", err)
				}
				requireCircuitMetric(t, "quota_circuit_open", 1)
				cached.fn = func() (*translation.Response, error) { return batchResponse("cached1", "cached2"), nil }
				now = service.nextProbe
				eligibleAt := service.nextProbe
				response, err := translationservice.TranslateBatch(context.Background(), service, []string{"one", "two"}, "en", "zh", "")
				if err != nil {
					t.Fatal(err)
				}
				if service.exhausted == test.clears || service.probing {
					t.Fatalf("exhausted=%v probing=%v", service.exhausted, service.probing)
				}
				if cached.callCount() != 1 || probe.callCount() != 1 {
					t.Fatal("first monthly result must come from uncached probe")
				}
				if test.clears {
					requireCircuitMetric(t, "quota_circuit_open", 0)
					requireCircuitMetric(t, "quota_next_probe_timestamp_seconds", 0)
					if !service.nextProbe.IsZero() || response.Segments[0].Text != "probe1" {
						t.Fatalf("probe not accepted: %v", response)
					}
				} else if !service.nextProbe.Equal(eligibleAt) || response.Segments[0].Text != "fallback1" {
					t.Fatal("invalid first probe must keep circuit open and remain eligible")
				}
				if !test.clears {
					requireCircuitMetric(t, "quota_circuit_open", 1)
					requireCircuitMetric(t, "quota_next_probe_timestamp_seconds", float64(eligibleAt.Unix()))
				}
				requireCircuitMetric(t, "quota_probe_in_progress", 0)
			})
		}
	}
}

func TestBatchFallbackKeepsPermanentErrors(t *testing.T) {
	want := errors.New("invalid credentials")
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, want }}
	next := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("a", "b"), nil }}
	service, err := NewBaiduFallbackService(primary, primary, next)
	if err != nil {
		t.Fatal(err)
	}
	_, err = translationservice.TranslateBatch(context.Background(), service, []string{"one", "two"}, "en", "zh", "")
	if !errors.Is(err, want) || next.callCount() != 0 {
		t.Fatalf("err=%v fallback calls=%d", err, next.callCount())
	}
}

func TestBaiduBatchHTTPCountFallback(t *testing.T) {
	models := make(chan string, 3)
	generalServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Form.Get("q") != "one\ntwo" {
			t.Errorf("unexpected general request: form=%v err=%v", r.Form, err)
		}
		models <- "text"
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"one two","dst":"merged"}]}`))
	}))
	defer generalServer.Close()
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["q"] != "one\ntwo" {
			t.Errorf("unexpected model request: payload=%v err=%v", payload, err)
		}
		models <- payload["model_type"]
		if payload["model_type"] == "nmt" {
			_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"one two","dst":"merged"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"one","dst":"一"},{"src":"two","dst":"二"}]}`))
	}))
	defer modelServer.Close()
	text, err := NewBaiduTranslator(Config{AppID: "app", AppKey: "key", BaseURL: generalServer.URL})
	if err != nil {
		t.Fatal(err)
	}
	modelConfig := LLMConfig{AppID: "app", APIKey: "key", BaseURL: modelServer.URL, ModelType: "nmt"}
	nmt, err := NewBaiduLLMTranslator(modelConfig)
	if err != nil {
		t.Fatal(err)
	}
	modelConfig.ModelType = "llm"
	llm, err := NewBaiduLLMTranslator(modelConfig)
	if err != nil {
		t.Fatal(err)
	}
	nmtTier, err := NewBaiduNMTFallbackService(nmt, nmt, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := NewBaiduFallbackService(text, text, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	response, err := translationservice.TranslateBatch(context.Background(), chain, []string{"one", "two"}, "en", "zh-CN", "ignored")
	if err != nil || response.Segments[0].Text != "一" || response.Segments[1].Text != "二" {
		t.Fatalf("response=%v err=%v", response, err)
	}
	for _, want := range []string{"text", "nmt", "llm"} {
		select {
		case got := <-models:
			if got != want {
				t.Fatalf("model=%s want=%s", got, want)
			}
		default:
			t.Fatal("missing upstream call")
		}
	}
	if len(models) != 0 || chain.exhausted || nmtTier.exhausted {
		t.Fatal("count mismatch must only advance this batch")
	}
}

func TestBatchMismatchWithExhaustedNMTKeepsTextAvailable(t *testing.T) {
	text := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("merged"), nil }}
	nmt := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	}}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("llm1", "llm2"), nil }}
	nmtTier, err := NewBaiduNMTFallbackService(nmt, nmt, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := NewBaiduFallbackService(text, text, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	_, err = translationservice.TranslateBatch(context.Background(), chain, []string{"one", "two"}, "en", "zh", "")
	if err != nil || chain.exhausted || !nmtTier.exhausted {
		t.Fatalf("err=%v text exhausted=%v nmt exhausted=%v", err, chain.exhausted, nmtTier.exhausted)
	}
	text.fn = func() (*translation.Response, error) { return batchResponse("text1", "text2"), nil }
	response, err := translationservice.TranslateBatch(context.Background(), chain, []string{"one", "two"}, "en", "zh", "")
	if err != nil || response.Segments[0].Text != "text1" || nmt.callCount() != 1 || llm.callCount() != 1 {
		t.Fatalf("response=%v err=%v nmt calls=%d llm calls=%d", response, err, nmt.callCount(), llm.callCount())
	}
}

func TestBatchInvalidBaiduPayloadFallsThrough(t *testing.T) {
	for _, payload := range []string{
		`{"error_code":52000,"trans_result":[]}`,
		`{"error_code":52000,"trans_result":[{"src":"one","dst":""},{"src":"two","dst":"二"}]}`,
	} {
		t.Run(payload, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(payload))
			}))
			defer upstream.Close()
			text, err := NewBaiduTranslator(Config{AppID: "app", AppKey: "key", BaseURL: upstream.URL})
			if err != nil {
				t.Fatal(err)
			}
			next := &fallbackTestProvider{fn: func() (*translation.Response, error) { return batchResponse("一", "二"), nil }}
			service, err := NewBaiduFallbackService(text, text, next)
			if err != nil {
				t.Fatal(err)
			}
			response, err := translationservice.TranslateBatch(context.Background(), service, []string{"one", "two"}, "en", "zh", "")
			if err != nil || response.Segments[0].Text != "一" || next.callCount() != 1 || service.exhausted {
				t.Fatalf("response=%v err=%v fallback calls=%d exhausted=%v", response, err, next.callCount(), service.exhausted)
			}
			// The same invalid success payload remains a direct error for single calls.
			_, err = service.Translate(context.Background(), "one", "en", "zh", nil)
			if !errors.Is(err, errInvalidBaiduResult) || next.callCount() != 1 {
				t.Fatalf("single route changed: %v", err)
			}
		})
	}
}

func (p *fallbackTestProvider) TranslateText(ctx context.Context, q, sl, tl, model string) (*translation.BatchResult, error) {
	response, err := p.TranslateWithModel(ctx, q, sl, tl, []string{"t"}, model)
	if response == nil {
		return nil, err
	}
	result := &translation.BatchResult{SourceLang: response.Src}
	for _, sentence := range response.Sentences {
		result.Segments = append(result.Segments, translation.Segment{Original: sentence.Orig, Text: sentence.Trans})
	}
	return result, err
}
