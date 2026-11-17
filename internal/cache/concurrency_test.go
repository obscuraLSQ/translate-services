package cache

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

// Controlled cache seam: delaying SET models the asynchronous write window.
// No Redis server, configuration credentials, or real Baidu endpoint is used.
type concurrencyCache struct {
	mu           sync.Mutex
	values       map[string][]byte
	writeStarted chan struct{}
	allowWrite   chan struct{}
	startOnce    sync.Once
	writeErr     error
}

func (c *concurrencyCache) Get(_ context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.values[key]...), nil
}
func (c *concurrencyCache) Set(ctx context.Context, key string, value []byte, _ time.Duration) error {
	if c.allowWrite != nil {
		c.startOnce.Do(func() { close(c.writeStarted) })
		select {
		case <-c.allowWrite:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if c.writeErr != nil {
		return c.writeErr
	}
	c.mu.Lock()
	c.values[key] = append([]byte(nil), value...)
	c.mu.Unlock()
	return nil
}
func (c *concurrencyCache) Delete(context.Context, string) error { return nil }
func (c *concurrencyCache) Ping(context.Context) error           { return nil }
func (c *concurrencyCache) Close() error                         { return nil }

// Done is evaluated when joining either flight layer or waiting at the gate.
// This synchronizes the experiment without timing sleeps.
type concurrencyContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (c *concurrencyContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Done()
}

func awaitConcurrency(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("review synchronization timed out")
	}
}

func TestBaiduCacheConcurrentRequests(t *testing.T) {
	for _, provider := range []string{"text", "nmt", "llm"} {
		for _, route := range []string{"single", "batch", "single_uncached", "batch_uncached"} {
			for _, scenario := range []string{"overlap_2", "async_write_gap", "overlap_3"} {
				if strings.HasSuffix(route, "_uncached") && scenario == "async_write_gap" {
					continue
				}
				t.Run(provider+"/"+route+"/"+scenario, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					defer cancel()
					var calls atomic.Int32
					blocked := make(chan struct{})
					release := make(chan struct{})
					var releaseOnce sync.Once
					unblock := func() { releaseOnce.Do(func() { close(release) }) }
					upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var q string
						if provider == "text" {
							_ = r.ParseForm()
							q = r.Form.Get("q")
						} else {
							var payload map[string]string
							_ = json.NewDecoder(r.Body).Decode(&payload)
							q = payload["q"]
						}
						if q == "blocker" {
							close(blocked)
							select {
							case <-release:
							case <-r.Context().Done():
								return
							}
						} else {
							calls.Add(1)
						}
						_ = json.NewEncoder(w).Encode(map[string]any{
							"from": "en", "to": "zh", "trans_result": []map[string]string{{"src": q, "dst": "你好"}},
						})
					}))
					defer upstream.Close()
					defer unblock()
					var service translator.TranslationService
					var err error
					if provider == "text" {
						service, err = translator.NewBaiduTranslator(translator.BaiduConfig{AppID: "app", AppKey: "key", BaseURL: upstream.URL})
					} else {
						service, err = translator.NewBaiduLLMTranslator(translator.BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: provider})
					}
					if err != nil {
						t.Fatal(err)
					}
					store := &concurrencyCache{values: make(map[string][]byte)}
					if scenario == "async_write_gap" {
						store.writeStarted = make(chan struct{})
						store.allowWrite = make(chan struct{})
						defer close(store.allowWrite)
					}
					cached := NewCachedTranslationService(service, store, CachedServiceConfig{Enabled: !strings.HasSuffix(route, "_uncached")})
					invoke := func(callCtx context.Context, q string) error {
						if strings.HasPrefix(route, "batch") {
							_, e := cached.TranslateBatch(callCtx, []string{q}, "en", "zh", provider)
							return e
						}
						_, e := cached.TranslateWithModel(callCtx, q, "en", "zh", nil, provider)
						return e
					}
					if scenario == "async_write_gap" {
						if err := invoke(ctx, "hello"); err != nil {
							t.Fatal(err)
						}
						awaitConcurrency(t, store.writeStarted)
						if err := invoke(ctx, "hello"); err != nil {
							t.Fatal(err)
						}
						if calls.Load() != 1 {
							t.Fatalf("calls=%d, expected shared upstream call=1", calls.Load())
						}
						t.Log("SET pending: identical request reused completed response without another upstream call")
						return
					}
					blockerResult := make(chan error, 1)
					go func() { blockerResult <- invoke(ctx, "blocker") }()
					awaitConcurrency(t, blocked)
					owner := &concurrencyContext{Context: ctx, entered: make(chan struct{})}
					ownerResult := make(chan error, 1)
					go func() { ownerResult <- invoke(owner, "hello") }()
					awaitConcurrency(t, owner.entered)
					waiters := 1
					if scenario == "overlap_3" {
						waiters = 2
					}
					waitCtx, waitCancel := context.WithTimeout(ctx, 700*time.Millisecond)
					defer waitCancel()
					results := make(chan error, waiters)
					for i := 0; i < waiters; i++ {
						follower := &concurrencyContext{Context: waitCtx, entered: make(chan struct{})}
						go func() { results <- invoke(follower, "hello") }()
						awaitConcurrency(t, follower.entered)
					}
					unblock()
					if err := <-blockerResult; err != nil {
						t.Fatal(err)
					}
					if err := <-ownerResult; err != nil {
						t.Fatal(err)
					}
					timeouts := 0
					for i := 0; i < waiters; i++ {
						err := <-results
						if errors.Is(err, context.DeadlineExceeded) {
							timeouts++
						} else if err != nil {
							t.Fatal(err)
						}
					}
					if calls.Load() != 1 {
						t.Fatalf("calls=%d, expected deduplicated=1", calls.Load())
					}
					if timeouts != 0 {
						t.Fatalf("timeouts=%d, expected all waiters notified", timeouts)
					}
					t.Logf("observed: %d identical requests, upstream=1, successful=%d, timed_out=%d", waiters+1, waiters+1-timeouts, timeouts)
				})
			}
		}
	}
}

type concurrencyProvider struct {
	fn func(context.Context) (*translation.Response, error)
}

func (p concurrencyProvider) Translate(ctx context.Context, _, _, _ string, _ []string) (*translation.Response, error) {
	return p.fn(ctx)
}
func (p concurrencyProvider) TranslateWithModel(ctx context.Context, _, _, _ string, _ []string, _ string) (*translation.Response, error) {
	return p.fn(ctx)
}
func (concurrencyProvider) GetName() string   { return "concurrency-test" }
func (concurrencyProvider) IsAvailable() bool { return true }

func awaitCacheIdle(t *testing.T, service *CachedTranslationService) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(3 * time.Second)
	defer timeout.Stop()
	for {
		service.flightMu.Lock()
		count := len(service.flights) + len(service.batchFlights)
		service.flightMu.Unlock()
		if count == 0 {
			return
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatalf("cache flights still active: %d", count)
		}
	}
}

func TestCacheFlightReleasedAfterWrite(t *testing.T) {
	for _, route := range []string{"single", "batch"} {
		for _, outcome := range []string{"success", "failure", "timeout"} {
			t.Run(route+"/"+outcome, func(t *testing.T) {
				store := &concurrencyCache{values: make(map[string][]byte), writeStarted: make(chan struct{}), allowWrite: make(chan struct{})}
				var releaseOnce sync.Once
				release := func() { releaseOnce.Do(func() { close(store.allowWrite) }) }
				defer release()
				if outcome == "failure" {
					store.writeErr = errors.New("cache unavailable")
				}
				var calls atomic.Int32
				provider := concurrencyProvider{fn: func(context.Context) (*translation.Response, error) {
					calls.Add(1)
					return &translation.Response{Src: "en", Sentences: []translation.Sentence{{Orig: "hello", Trans: "你好"}}}, nil
				}}
				service := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true, WriteTimeout: 100 * time.Millisecond})
				invoke := func() (*translation.BatchResult, error) {
					if route == "batch" {
						return service.TranslateBatch(context.Background(), []string{"hello"}, "en", "zh", "")
					}
					response, err := service.Translate(context.Background(), "hello", "en", "zh", nil)
					if response == nil {
						return nil, err
					}
					return &translation.BatchResult{SourceLang: response.Src, Segments: []translation.Segment{{Text: response.Sentences[0].Trans}}}, err
				}
				first, err := invoke()
				if err != nil {
					t.Fatal(err)
				}
				awaitConcurrency(t, store.writeStarted)
				// A caller can modify its own response while the original is being cached.
				first.Segments[0].Text = "caller modification"
				second, err := invoke()
				if err != nil || second.Segments[0].Text != "你好" || calls.Load() != 1 {
					t.Fatalf("pending write response=%+v err=%v calls=%d", second, err, calls.Load())
				}
				if outcome != "timeout" {
					release()
				}
				awaitCacheIdle(t, service)
				third, err := invoke()
				if err != nil || third.Segments[0].Text != "你好" {
					t.Fatalf("response=%+v err=%v", third, err)
				}
				wantCalls := int32(1)
				if outcome != "success" {
					wantCalls = 2
				}
				if calls.Load() != wantCalls {
					t.Fatalf("calls=%d want=%d", calls.Load(), wantCalls)
				}
				awaitCacheIdle(t, service)
			})
		}
	}
}

func TestCacheFlightWaiterCancellationAndResponseIsolation(t *testing.T) {
	fixture := &translation.Response{
		Src: "en", Sentences: []translation.Sentence{{Trans: "你好"}},
		Dict:                    []translation.Dictionary{{Entry: []translation.DictEntry{{ReverseTranslation: []string{"hello"}}}}},
		Spell:                   &translation.SpellCheck{SpellRes: "hello"},
		LDResult:                &translation.LanguageDetectionResult{Srclangs: []string{"en"}, SrclangsConfidences: []float64{1}},
		AlternativeTranslations: []translation.AlternativeTranslation{{Alternative: []translation.Alternative{{WordPostproc: "您好"}}}},
		Examples:                &translation.Examples{Examples: []translation.Example{{Text: "example", LabelInfo: &translation.LabelInfo{Subject: []string{"subject"}}}}},
	}
	store := &concurrencyCache{values: make(map[string][]byte), writeStarted: make(chan struct{}), allowWrite: make(chan struct{})}
	defer close(store.allowWrite)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	provider := concurrencyProvider{fn: func(context.Context) (*translation.Response, error) {
		close(started)
		<-release
		return fixture, nil
	}}
	service := NewCachedTranslationService(provider, store, CachedServiceConfig{Enabled: true})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	type result struct {
		response *translation.Response
		err      error
	}
	ownerResult := make(chan result, 1)
	go func() { r, e := service.Translate(ctx, "hello", "en", "zh", nil); ownerResult <- result{r, e} }()
	awaitConcurrency(t, started)
	waitCtx, waitCancel := context.WithCancel(ctx)
	waiter := &concurrencyContext{Context: waitCtx, entered: make(chan struct{})}
	waitResult := make(chan error, 1)
	go func() { _, err := service.Translate(waiter, "hello", "en", "zh", nil); waitResult <- err }()
	awaitConcurrency(t, waiter.entered)
	waitCancel()
	if err := <-waitResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiter err=%v", err)
	}
	unblock()
	owner := <-ownerResult
	if owner.err != nil {
		t.Fatal(owner.err)
	}
	awaitConcurrency(t, store.writeStarted)
	owner.response.Sentences[0].Trans = "changed"
	owner.response.Dict[0].Entry[0].ReverseTranslation[0] = "changed"
	owner.response.Spell.SpellRes = "changed"
	owner.response.LDResult.Srclangs[0] = "changed"
	owner.response.LDResult.SrclangsConfidences[0] = 0
	owner.response.AlternativeTranslations[0].Alternative[0].WordPostproc = "changed"
	owner.response.Examples.Examples[0].Text = "changed"
	owner.response.Examples.Examples[0].LabelInfo.Subject[0] = "changed"
	shared, err := service.Translate(ctx, "hello", "en", "zh", nil)
	if err != nil || !reflect.DeepEqual(shared, fixture) {
		t.Fatalf("shared response mutated: %+v err=%v", shared, err)
	}
}

func TestCacheFlightFailureReleasesWaitersAndAllowsRetry(t *testing.T) {
	for _, failure := range []string{"error", "panic"} {
		t.Run(failure, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			defer unblock()
			var calls atomic.Int32
			upstreamErr := errors.New("upstream failed")
			provider := concurrencyProvider{fn: func(context.Context) (*translation.Response, error) {
				if calls.Add(1) == 1 {
					close(started)
					<-release
					if failure == "panic" {
						panic("provider panic")
					}
					return nil, upstreamErr
				}
				return &translation.Response{Sentences: []translation.Sentence{{Trans: "recovered"}}}, nil
			}}
			service := NewCachedTranslationService(provider, &concurrencyCache{values: make(map[string][]byte)}, CachedServiceConfig{Enabled: true})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			ownerDone := make(chan struct{})
			go func() {
				defer close(ownerDone)
				defer func() {
					if p := recover(); p != nil && failure != "panic" {
						t.Errorf("unexpected panic: %v", p)
					}
				}()
				_, err := service.Translate(ctx, "hello", "en", "zh", nil)
				if failure == "error" && !errors.Is(err, upstreamErr) {
					t.Errorf("owner err=%v", err)
				}
			}()
			awaitConcurrency(t, started)
			results := make(chan error, 2)
			for i := 0; i < 2; i++ {
				waiter := &concurrencyContext{Context: ctx, entered: make(chan struct{})}
				go func() { _, err := service.Translate(waiter, "hello", "en", "zh", nil); results <- err }()
				awaitConcurrency(t, waiter.entered)
			}
			unblock()
			awaitConcurrency(t, ownerDone)
			for i := 0; i < 2; i++ {
				if err := <-results; err == nil || errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("waiter err=%v", err)
				}
			}
			awaitCacheIdle(t, service)
			if _, err := service.Translate(ctx, "hello", "en", "zh", nil); err != nil {
				t.Fatal(err)
			}
			awaitCacheIdle(t, service)
			if calls.Load() != 2 {
				t.Fatalf("retry calls=%d", calls.Load())
			}
		})
	}
}
