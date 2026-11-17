package translator

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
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

func TestBaiduFallbackUsesNextTierForTransientErrorsWithoutTrippingCircuit(t *testing.T) {
	transient := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, transient }}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("probe"), nil }}
	fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("fallback"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, fallback)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		response, err := translateFallback(t, service)
		if err != nil || response.Sentences[0].Trans != "fallback" {
			t.Fatalf("response=%v err=%v", response, err)
		}
	}
	if service.exhausted || primary.callCount() != 2 || fallback.callCount() != 2 {
		t.Fatalf("transient error changed circuit: exhausted=%v primary=%d fallback=%d", service.exhausted, primary.callCount(), fallback.callCount())
	}
}

func TestBaiduFallbackRetriesMonthlyProbeAfterTransientError(t *testing.T) {
	transient := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		return nil, &BaiduAPIError{Code: BaiduCodeQuotaExhausted, Message: "quota"}
	}}
	probe := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, transient }}
	fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("fallback"), nil }}
	service, err := NewBaiduFallbackService(primary, probe, fallback)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	service.exhausted = true
	service.nextProbe = now
	for range 2 {
		response, err := translateFallback(t, service)
		if err != nil || response.Sentences[0].Trans != "fallback" {
			t.Fatalf("response=%v err=%v", response, err)
		}
		if !service.exhausted || service.probing || !service.nextProbe.Equal(now) {
			t.Fatalf("probe state changed after transient error: exhausted=%v probing=%v next=%v", service.exhausted, service.probing, service.nextProbe)
		}
	}
	probe.fn = func() (*translation.Response, error) { return fallbackResponse("recovered"), nil }
	response, err := translateFallback(t, service)
	if err != nil || response.Sentences[0].Trans != "recovered" || service.exhausted {
		t.Fatalf("probe did not recover: response=%v err=%v exhausted=%v", response, err, service.exhausted)
	}
	if probe.callCount() != 3 || fallback.callCount() != 2 {
		t.Fatalf("transient probe was deferred: probe=%d fallback=%d", probe.callCount(), fallback.callCount())
	}
}

func TestBaiduFallbackDoesNotCallNextTierAfterContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		return nil, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	}}
	fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("fallback"), nil }}
	service, err := NewBaiduFallbackService(primary, primary, fallback)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Translate(ctx, "hello", "en", "zh", nil)
	if !errors.Is(err, context.Canceled) || primary.callCount() != 0 || fallback.callCount() != 0 {
		t.Fatalf("err=%v primary calls=%d fallback calls=%d, want cancellation without provider calls", err, primary.callCount(), fallback.callCount())
	}
}

func TestBaiduFallbackProviderDeadlineUsesNextTierOnlyWhileRequestActive(t *testing.T) {
	primary := &fallbackTestProvider{fn: func() (*translation.Response, error) { return nil, context.DeadlineExceeded }}
	fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("fallback"), nil }}
	service, err := NewBaiduFallbackService(primary, primary, fallback)
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Translate(context.Background(), "hello", "en", "zh", nil)
	if err != nil || response.Sentences[0].Trans != "fallback" {
		t.Fatalf("provider deadline response=%v err=%v", response, err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = service.Translate(ctx, "hello", "en", "zh", nil)
	if !errors.Is(err, context.DeadlineExceeded) || fallback.callCount() != 1 {
		t.Fatalf("request deadline err=%v fallback calls=%d", err, fallback.callCount())
	}
}

func TestBaiduFallbackProbeCleanupDoesNotClearNewProbe(t *testing.T) {
	transient := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	secondProbeStarted := make(chan struct{})
	releaseSecondProbe := make(chan struct{})
	firstFallbackStarted := make(chan struct{})
	releaseFirstFallback := make(chan struct{})
	probe := &fallbackTestProvider{}
	probe.fn = func() (*translation.Response, error) {
		if probe.callCount() == 1 {
			return nil, transient
		}
		close(secondProbeStarted)
		<-releaseSecondProbe
		return fallbackResponse("recovered"), nil
	}
	fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) {
		close(firstFallbackStarted)
		<-releaseFirstFallback
		return fallbackResponse("fallback"), nil
	}}
	service, err := NewBaiduFallbackService(probe, probe, fallback)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	service.exhausted = true
	service.nextProbe = now
	firstDone := make(chan error, 1)
	go func() {
		_, err := service.Translate(context.Background(), "hello", "en", "zh", nil)
		firstDone <- err
	}()
	<-firstFallbackStarted
	secondDone := make(chan error, 1)
	go func() {
		_, err := service.Translate(context.Background(), "hello", "en", "zh", nil)
		secondDone <- err
	}()
	<-secondProbeStarted
	close(releaseFirstFallback)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	service.mu.Lock()
	probing := service.probing
	service.mu.Unlock()
	close(releaseSecondProbe)
	if !probing {
		t.Fatal("completed fallback cleared a newer probe")
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
}

func TestBaiduHTTPStatusFallbackClassification(t *testing.T) {
	for _, tt := range []struct {
		status   int
		fallback bool
	}{
		{http.StatusRequestTimeout, true},
		{http.StatusBadGateway, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusGatewayTimeout, true},
		{http.StatusInternalServerError, false},
		{http.StatusTooManyRequests, false},
		{http.StatusBadRequest, false},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte("upstream unavailable"))
			}))
			defer server.Close()
			primary, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			fallback := &fallbackTestProvider{fn: func() (*translation.Response, error) { return fallbackResponse("fallback"), nil }}
			service, err := NewBaiduFallbackService(primary, primary, fallback)
			if err != nil {
				t.Fatal(err)
			}
			response, err := translateFallback(t, service)
			if tt.fallback {
				if err != nil || response.Sentences[0].Trans != "fallback" || fallback.callCount() != 1 {
					t.Fatalf("status=%d response=%v err=%v fallback=%d", tt.status, response, err, fallback.callCount())
				}
			} else if err == nil || response != nil || fallback.callCount() != 0 {
				t.Fatalf("status=%d response=%v err=%v fallback=%d", tt.status, response, err, fallback.callCount())
			}
		})
	}
}

func TestBaiduTransientErrorClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "connection reset", err: &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}, want: true},
		{name: "temporary http status", err: &baiduHTTPStatusError{statusCode: http.StatusServiceUnavailable}, want: true},
		{name: "truncated body", err: io.ErrUnexpectedEOF, want: true},
		{name: "closed connection", err: io.EOF, want: true},
		{name: "permanent dns", err: &net.DNSError{Err: "no such host", Name: "invalid.example"}, want: false},
		{name: "bad request", err: &baiduHTTPStatusError{statusCode: http.StatusBadRequest}, want: false},
		{name: "business error", err: &BaiduAPIError{Code: 58001, Message: "invalid language"}, want: false},
		{name: "request canceled", err: context.Canceled, want: false},
		{name: "provider deadline", err: context.DeadlineExceeded, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBaiduTransientError(tt.err); got != tt.want {
				t.Fatalf("isBaiduTransientError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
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
		t.Fatalf("initial quota error should use fallback: %v", err)
	}
	now = time.Date(2026, time.December, 1, 0, 0, 0, 0, zone)
	if _, err := translateFallback(t, service); err == nil || !strings.Contains(err.Error(), "invalid response") {
		t.Fatalf("permanent probe error should be returned, got %v", err)
	}
	if _, err := translateFallback(t, service); err != nil {
		t.Fatalf("next request in month should use fallback: %v", err)
	}
	now = time.Date(2027, time.January, 1, 0, 0, 0, 0, zone)
	if _, err := translateFallback(t, service); err == nil || !strings.Contains(err.Error(), "invalid response") {
		t.Fatalf("permanent probe error should be returned again next month, got %v", err)
	}
	if _, err := translateFallback(t, service); err != nil {
		t.Fatalf("next request in month should use fallback: %v", err)
	}
	if probe.callCount() != 2 || llm.callCount() != 3 {
		t.Fatalf("probe=%d llm=%d, want one probe per month and fallback outside permanent probe requests", probe.callCount(), llm.callCount())
	}
}
