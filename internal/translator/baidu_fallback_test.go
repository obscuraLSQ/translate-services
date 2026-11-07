package translator

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/XgzK/translate-services/internal/translation"
)

type fallbackTestProvider struct {
	mu    sync.Mutex
	calls int
	fn    func() (*translation.Response, error)
}

func (p *fallbackTestProvider) Translate(ctx context.Context, q, sl, tl string, dt []string) (*translation.Response, error) {
	return p.TranslateWithModel(ctx, q, sl, tl, dt, "")
}

func (p *fallbackTestProvider) TranslateWithModel(context.Context, string, string, string, []string, string) (*translation.Response, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	return p.fn()
}

func (p *fallbackTestProvider) GetName() string   { return "test" }
func (p *fallbackTestProvider) IsAvailable() bool { return true }

func (p *fallbackTestProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func fallbackResponse(value string) *translation.Response {
	return &translation.Response{Sentences: []translation.Sentence{{Trans: value}}}
}

func translateFallback(t *testing.T, service *BaiduFallbackService) (*translation.Response, error) {
	t.Helper()
	return service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
}

func TestBaiduFallbackReturnsErrorOnProviderPanic(t *testing.T) {
	for _, stage := range []string{"primary", "probe", "fallback_after_quota", "fallback_open"} {
		for _, panicCase := range []struct {
			name  string
			value any
		}{
			{name: "string", value: "provider crashed"},
			{name: "error", value: errors.New("provider crashed")},
		} {
			t.Run(stage+"/"+panicCase.name, func(t *testing.T) {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("provider panic escaped: %v", r)
					}
				}()
				success := func() (*translation.Response, error) { return fallbackResponse("ok"), nil }
				crash := func() (*translation.Response, error) { panic(panicCase.value) }
				primary := &fallbackTestProvider{fn: success}
				probe := &fallbackTestProvider{fn: success}
				llm := &fallbackTestProvider{fn: success}
				service, err := NewBaiduFallbackService(primary, probe, llm)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
				service.now = func() time.Time { return now }
				switch stage {
				case "primary":
					primary.fn = crash
				case "probe":
					service.exhausted = true
					service.nextProbe = now
					probe.fn = crash
				case "fallback_after_quota":
					primary.fn = func() (*translation.Response, error) {
						return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
					}
					llm.fn = crash
				case "fallback_open":
					service.exhausted = true
					service.nextProbe = nextBaiduQuotaMonth(now)
					llm.fn = crash
				}

				response, err := translateFallback(t, service)
				if response != nil || err == nil || !strings.Contains(err.Error(), "翻译服务 panic: provider crashed") {
					t.Fatalf("response=%v err=%v, want nil response and explicit panic error", response, err)
				}
				if service.probing {
					t.Fatal("panic must not leave a probe in progress")
				}
				if stage == "probe" {
					if !service.exhausted || !service.nextProbe.Equal(now) {
						t.Fatal("panic must preserve the circuit and probe schedule")
					}
					probe.fn = success
					response, err = translateFallback(t, service)
					if err != nil || response == nil || service.exhausted || service.probing || probe.callCount() != 2 {
						t.Fatalf("probe retry response=%v err=%v exhausted=%v probing=%v calls=%d", response, err, service.exhausted, service.probing, probe.callCount())
					}
				}
			})
		}
	}
}

func TestBaiduAPIErrorCodes(t *testing.T) {
	for _, data := range []string{
		"{\"error_code\":\"54004\",\"error_msg\":\"quota\"}",
		"{\"error_code\":54004,\"error_msg\":\"quota\"}",
	} {
		_, err := parseBaiduResponse([]byte(data))
		var apiErr *BaiduAPIError
		if !errors.As(err, &apiErr) || apiErr.Code != BaiduCodeQuotaExhausted || !IsBaiduQuotaExhausted(err) {
			t.Fatalf("error = %v, want typed quota error", err)
		}
	}
	_, err := parseBaiduResponse([]byte("{\"error_code\":54003,\"error_msg\":\"rate limit\"}"))
	if IsBaiduQuotaExhausted(err) {
		t.Fatalf("rate limit must not be treated as quota exhaustion: %v", err)
	}
	result, err := parseBaiduResponse([]byte("{\"error_code\":52000,\"trans_result\":[{\"src\":\"hello\",\"dst\":\"你好\"}]}"))
	if err != nil || len(result.TransResult) != 1 {
		t.Fatalf("52000 with trans_result must succeed: result=%v, err=%v", result, err)
	}
	if _, err := parseBaiduResponse([]byte("{\"error_code\":52000}")); err == nil {
		t.Fatal("52000 without translation result must not close the circuit")
	}
	if _, err := parseBaiduResponse([]byte("{\"error_code\":52000,\"trans_result\":[{\"src\":\"hello\",\"dst\":\"\"}]}")); err == nil {
		t.Fatal("52000 with an empty translation must not close the circuit")
	}
}

func TestBaiduAdaptersReturnTypedQuotaError(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("{\"error_code\":\"54004\",\"error_msg\":\"quota\"}"))
			}))
			defer server.Close()
			general, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			llm, err := NewBaiduLLMTranslator(BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			for _, provider := range []TranslationService{general, llm} {
				_, err := provider.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
				if !IsBaiduQuotaExhausted(err) {
					t.Fatalf("%s error = %v, want typed quota error", provider.GetName(), err)
				}
			}
		})
	}
}

func TestBaiduFallbackProbesOnceNextMonthWithRealRequest(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, time.November, 30, 23, 59, 0, 0, zone)
	quota := &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, quota }}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("通用翻译恢复"), nil }}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("大模型翻译"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, llm)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		response, err := translateFallback(t, service)
		if err != nil || response.Sentences[0].Trans != "大模型翻译" {
			t.Fatalf("fallback response = %v, err=%v", response, err)
		}
	}
	if primary.callCount() != 1 || probe.callCount() != 0 || llm.callCount() != 2 {
		t.Fatalf("November calls: primary=%d probe=%d llm=%d", primary.callCount(), probe.callCount(), llm.callCount())
	}

	now = time.Date(2026, time.December, 1, 0, 0, 0, 0, zone)
	response, err := translateFallback(t, service)
	if err != nil || response.Sentences[0].Trans != "通用翻译恢复" || probe.callCount() != 1 {
		t.Fatalf("December probe response=%v err=%v calls=%d", response, err, probe.callCount())
	}
}

func TestBaiduFallbackDefersFailedProbeUntilFollowingMonth(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, zone)
	quota := &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, quota }}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, quota }}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, quota }}
	service, err := NewBaiduFallbackService(primary, probe, llm)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	_, err = translateFallback(t, service)
	if !IsBaiduQuotaExhausted(err) {
		t.Fatalf("LLM quota error must remain identifiable: %v", err)
	}
	now = time.Date(2026, time.December, 1, 0, 0, 0, 0, zone)
	for i := 0; i < 2; i++ {
		_, err = translateFallback(t, service)
		if !IsBaiduQuotaExhausted(err) {
			t.Fatalf("LLM quota error must remain identifiable: %v", err)
		}
	}
	if primary.callCount() != 1 || probe.callCount() != 1 || llm.callCount() != 3 {
		t.Fatalf("calls: primary=%d probe=%d llm=%d", primary.callCount(), probe.callCount(), llm.callCount())
	}
}

func TestBaiduFallbackDoesNotSwitchOnOtherPrimaryErrors(t *testing.T) {
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, errors.New("network failure") }}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("probe"), nil }}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("llm"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, llm)
	if err != nil {
		t.Fatal(err)
	}
	_, err = translateFallback(t, service)
	if err == nil || probe.callCount() != 0 || llm.callCount() != 0 {
		t.Fatalf("unexpected fallback on ordinary error: err=%v llm=%d", err, llm.callCount())
	}
}

func TestBaiduFallbackAllowsOnlyOneConcurrentMonthlyProbe(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, zone)
	quota := &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, quota }}
	started := make(chan struct{})
	release := make(chan struct{})
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		close(started)
		<-release
		return fallbackResponse("recovered"), nil
	}}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("llm"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, llm)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	if _, err := translateFallback(t, service); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, time.December, 1, 0, 0, 0, 0, zone)
	probeDone := make(chan error, 1)
	go func() {
		_, err := service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
		probeDone <- err
	}()
	<-started
	response, err := translateFallback(t, service)
	if err != nil || response.Sentences[0].Trans != "llm" {
		t.Fatalf("request during probe = %v, err=%v", response, err)
	}
	close(release)
	if err := <-probeDone; err != nil {
		t.Fatal(err)
	}
	if probe.callCount() != 1 || llm.callCount() != 2 {
		t.Fatalf("probe=%d llm=%d, want one probe and two fallbacks", probe.callCount(), llm.callCount())
	}
}

func TestBaiduFallbackKeepsCircuitOpenWhenProbeResponseFails(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, zone)
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	}}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, errors.New("invalid response") }}
	llm := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("llm"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, llm)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	if _, err := translateFallback(t, service); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, time.December, 1, 0, 0, 0, 0, zone)
	for i := 0; i < 2; i++ {
		if _, err := translateFallback(t, service); err != nil {
			t.Fatal(err)
		}
	}
	if probe.callCount() != 1 || llm.callCount() != 3 {
		t.Fatalf("probe=%d llm=%d, want one December probe", probe.callCount(), llm.callCount())
	}
}
