package baidu

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
)

type fixedModelTestProvider struct {
	*fallbackTestProvider
	t     *testing.T
	model string
}

func (p *fixedModelTestProvider) TranslateBatch(ctx context.Context, texts []string, sl string, tl string, model string) (*translation.BatchResult, error) {
	p.t.Helper()
	if model != p.model {
		p.t.Errorf("model = %q, want %q", model, p.model)
	}
	return p.fallbackTestProvider.TranslateBatch(ctx, texts, sl, tl, model)
}

func TestBaiduThreeTierFallbackProbesEachMachineTierMonthly(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, time.November, 30, 23, 59, 0, 0, zone)
	quota := func() (*translation.BatchResult, error) {
		return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	}
	success := func(text string) func() (*translation.BatchResult, error) {
		return func() (*translation.BatchResult, error) { return fallbackResponse(text), nil }
	}
	text := &fallbackTestProvider{fn: quota}
	textProbe := &fallbackTestProvider{fn: quota}
	nmt := &fixedModelTestProvider{&fallbackTestProvider{fn: quota}, t, "nmt"}
	nmtProbe := &fixedModelTestProvider{&fallbackTestProvider{fn: quota}, t, "nmt"}
	llm := &fixedModelTestProvider{&fallbackTestProvider{fn: success("llm")}, t, "llm"}
	nmtTier, err := NewBaiduNMTFallbackService(nmt, nmtProbe, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := NewBaiduFallbackService(text, textProbe, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	chain.now = func() time.Time { return now }
	nmtTier.now = func() time.Time { return now }
	translate := func(want string) {
		t.Helper()
		// A request model must not override the fixed nmt -> llm order.
		response, err := chain.TranslateBatch(context.Background(), []string{"hello"}, "en", "zh", "request-model")
		if err != nil || response == nil || response.Segments[0].Text != want {
			t.Fatalf("response=%v err=%v, want %q", response, err, want)
		}
	}
	translate("llm")
	// Simulate cached successes: monthly probes must still use the raw providers.
	text.fn = success("cached text")
	nmt.fn = success("cached nmt")
	translate("llm")
	if text.callCount() != 1 || nmt.callCount() != 1 || llm.callCount() != 2 {
		t.Fatalf("November calls: text=%d nmt=%d llm=%d", text.callCount(), nmt.callCount(), llm.callCount())
	}
	// Beijing month boundary is still November 30 in UTC.
	now = time.Date(2026, time.November, 30, 16, 0, 0, 0, time.UTC)
	translate("llm")
	translate("llm")
	if textProbe.callCount() != 1 || nmtProbe.callCount() != 1 || llm.callCount() != 4 {
		t.Fatalf("December calls: textProbe=%d nmtProbe=%d llm=%d", textProbe.callCount(), nmtProbe.callCount(), llm.callCount())
	}
	// Text remains exhausted; only nmt recovers in January.
	now = time.Date(2027, time.January, 1, 0, 0, 0, 0, zone)
	nmtProbe.fn = success("recovered nmt")
	translate("recovered nmt")
	translate("cached nmt")
	if !chain.exhausted || nmtTier.exhausted || nmtProbe.callCount() != 2 || llm.callCount() != 4 {
		t.Fatalf("January state: textExhausted=%v nmtExhausted=%v nmtProbe=%d llm=%d", chain.exhausted, nmtTier.exhausted, nmtProbe.callCount(), llm.callCount())
	}
	// Text recovers in February and resumes first priority.
	now = time.Date(2027, time.February, 1, 0, 0, 0, 0, zone)
	textProbe.fn = success("recovered text")
	translate("recovered text")
	translate("cached text")
	if chain.exhausted || textProbe.callCount() != 3 || nmtProbe.callCount() != 2 {
		t.Fatalf("February state: textExhausted=%v textProbe=%d nmtProbe=%d", chain.exhausted, textProbe.callCount(), nmtProbe.callCount())
	}
}

func TestBaiduNMTFallbackOnlyTripsOnQuotaAndKeepsLLMErrors(t *testing.T) {
	for _, quotaError := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary_error", true: "quota_error"}[quotaError], func(t *testing.T) {
			primaryErr := errors.New("network failure")
			var nmtErr error = primaryErr
			if quotaError {
				nmtErr = &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "nmt quota"}
			}
			nmt := &fixedModelTestProvider{&fallbackTestProvider{fn: func() (*translation.BatchResult, error) { return nil, nmtErr }}, t, "nmt"}
			llmErr := &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "llm quota"}
			llm := &fixedModelTestProvider{&fallbackTestProvider{fn: func() (*translation.BatchResult, error) { return nil, llmErr }}, t, "llm"}
			service, err := NewBaiduNMTFallbackService(nmt, nmt, llm)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				_, err = translateFallback(t, service)
				want := error(primaryErr)
				if quotaError {
					want = llmErr
				}
				if !errors.Is(err, want) {
					t.Fatalf("error=%v, want %v", err, want)
				}
			}
			if quotaError {
				if nmt.callCount() != 1 || llm.callCount() != 2 {
					t.Fatalf("calls: nmt=%d llm=%d", nmt.callCount(), llm.callCount())
				}
			} else if service.exhausted || nmt.callCount() != 2 || llm.callCount() != 0 {
				t.Fatalf("ordinary error: exhausted=%v nmt=%d llm=%d", service.exhausted, nmt.callCount(), llm.callCount())
			}
		})
	}
}

func TestBaiduThreeTierFallbackUsesLLMForTransientNMTErrors(t *testing.T) {
	quota := func() (*translation.BatchResult, error) {
		return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "text quota"}
	}
	nmtTransient := func() (*translation.BatchResult, error) {
		return nil, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	}
	text := &fallbackTestProvider{fn: quota}
	nmt := &fixedModelTestProvider{&fallbackTestProvider{fn: nmtTransient}, t, "nmt"}
	llm := &fixedModelTestProvider{&fallbackTestProvider{fn: func() (*translation.BatchResult, error) {
		return fallbackResponse("llm"), nil
	}}, t, "llm"}
	nmtTier, err := NewBaiduNMTFallbackService(nmt, nmt, llm)
	if err != nil {
		t.Fatal(err)
	}
	chain, err := NewBaiduFallbackService(text, text, nmtTier)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		response, err := translateFallback(t, chain)
		if err != nil || response.Segments[0].Text != "llm" {
			t.Fatalf("response=%v err=%v", response, err)
		}
	}
	if !chain.exhausted || nmtTier.exhausted || text.callCount() != 1 || nmt.callCount() != 2 || llm.callCount() != 2 {
		t.Fatalf("unexpected states: textExhausted=%v nmtExhausted=%v calls=%d/%d/%d", chain.exhausted, nmtTier.exhausted, text.callCount(), nmt.callCount(), llm.callCount())
	}
}
