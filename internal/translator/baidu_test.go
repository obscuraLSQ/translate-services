package translator

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBaiduTranslator(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/trans/vip/translate" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		if r.Form.Get("appid") != "app" || r.Form.Get("q") != "hello" || r.Form.Get("from") != "en" || r.Form.Get("to") != "zh" || r.Form.Get("needIntervene") != "1" {
			t.Fatalf("unexpected request parameters: %#v", r.Form)
		}
		hash := md5.Sum([]byte("apphello" + r.Form.Get("salt") + "key"))
		if r.Form.Get("sign") != hex.EncodeToString(hash[:]) {
			t.Fatalf("unexpected sign: %s", r.Form.Get("sign"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"from": "en", "to": "zh",
			"trans_result": []map[string]string{{"src": "hello", "dst": "你好"}},
		})
	}))
	defer server.Close()

	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", NeedIntervene: true, BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Translate(context.Background(), "hello", "en", "zh-CN", []string{"t"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Src != "en" || len(response.Sentences) != 1 || response.Sentences[0].Trans != "你好" {
		t.Fatalf("unexpected response: %#v", response)
	}
}

func TestCleanBaiduText(t *testing.T) {
	input := `<p>Hello&nbsp;<strong>world</strong>&#33;</p>`
	if got, want := cleanBaiduText(input), "Helloworld"; got != want {
		t.Fatalf("cleanBaiduText() = %q, want %q", got, want)
	}
	if got, want := cleanBaiduText("  hello   world  \n next  line "), "hello world\nnext line"; got != want {
		t.Fatalf("cleanBaiduText() whitespace = %q, want %q", got, want)
	}
}

func TestBaiduTranslatorCleansQueryBeforeUpstreamRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if got, want := r.Form.Get("q"), "Helloworld"; got != want {
			t.Fatalf("upstream q = %q, want %q", got, want)
		}
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"Helloworld","dst":"你好"}]}`))
	}))
	defer server.Close()

	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Translate(context.Background(), `<p>Hello&nbsp;<strong>world</strong>&#33;</p>`, "en", "zh", []string{"t"}); err != nil {
		t.Fatal(err)
	}
}

func TestBaiduCacheKeyVariantsNormalizeCleanedAliases(t *testing.T) {
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	variants := service.CacheKeyVariants(`<p> hello </p>`, "en", "zh-CN", "")
	if len(variants) != 2 || variants[0].Text != "hello" || variants[0].SourceLang != "en" || variants[1].SourceLang != "auto" {
		t.Fatalf("unexpected cache key variants: %#v", variants)
	}
}

func TestBaiduTranslatorWaiterRechecksDetectedSourceLanguage(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			close(started)
			<-release
			_, _ = w.Write([]byte(`{"from":"fr","to":"zh","trans_result":[{"src":"hello","dst":"你好"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"hello","dst":"你好"}]}`))
	}))
	defer server.Close()
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	firstDone := make(chan error, 1)
	go func() {
		_, err := service.Translate(context.Background(), "hello", "auto", "zh", []string{"t"})
		firstDone <- err
	}()
	<-started
	waiterDone := make(chan error, 1)
	go func() {
		_, err := service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
		waiterDone <- err
	}()
	time.Sleep(10 * time.Millisecond)
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-waiterDone; err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("upstream calls after mismatched auto result = %d, want 2", calls)
	}
}

func TestBaiduTranslatorRejectsOversizedText(t *testing.T) {
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		strings.Repeat("a", maxBaiduQueryChars+1),
		strings.Repeat("中", maxBaiduQueryChars+1),
		strings.Repeat("😀", maxBaiduQueryBytes/4+1),
	} {
		if _, err := service.Translate(context.Background(), query, "en", "zh", nil); err == nil {
			t.Fatal("expected oversized text error")
		}
	}
}

type baiduTestTransport func(*http.Request) (*http.Response, error)

func (f baiduTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBaiduTranslatorRateLimit(t *testing.T) {
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	starts := make(chan time.Time, 3)
	service.client.Transport = baiduTestTransport(func(r *http.Request) (*http.Response, error) {
		starts <- time.Now()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"from":"en","to":"zh","trans_result":[{"src":"hello","dst":"你好"}]}`)), Header: make(http.Header)}, nil
	})
	finished := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func(query string) {
			_, err := service.Translate(context.Background(), query, "en", "zh", nil)
			finished <- err
		}(fmt.Sprintf("hello-%d", i))
	}
	previous := <-starts
	for range 2 {
		current := <-starts
		if current.Sub(previous) < baiduRequestInterval {
			t.Errorf("request interval = %s", current.Sub(previous))
		}
		previous = current
	}
	for range 3 {
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
}

func TestBaiduTranslatorCanceledWaitDoesNotSend(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint(busy), func(t *testing.T) {
			service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key"})
			if err != nil {
				t.Fatal(err)
			}
			service.nextRequest = time.Now().Add(time.Hour)
			if busy {
				service.requestGate <- struct{}{}
			}
			service.client.Transport = baiduTestTransport(func(*http.Request) (*http.Response, error) {
				t.Error("canceled request reached upstream")
				return nil, errors.New("unexpected request")
			})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			_, err = service.Translate(ctx, "hello", "en", "zh", nil)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("unexpected error: %v", err)
			}
			if !busy && len(service.requestGate) != 0 {
				t.Fatal("request gate was not released")
			}
		})
	}
}

func TestBaiduTranslatorAccepts2000UnicodeCharacters(t *testing.T) {
	query := strings.Repeat("中", maxBaiduQueryChars)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("q") != query {
			t.Error("query changed or truncated")
		}
		_, _ = w.Write([]byte(`{"from":"zh","to":"en","trans_result":[{"src":"中","dst":"Chinese"}]}`))
	}))
	defer server.Close()
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Translate(context.Background(), query, "zh", "en", nil); err != nil {
		t.Fatal(err)
	}
}

func TestBaiduTranslatorPreservesBatchResultOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("q") != "first\nsecond" {
			t.Fatalf("unexpected batch query: %q", r.Form.Get("q"))
		}
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"first","dst":"第一"},{"src":"second","dst":"第二"}]}`))
	}))
	defer server.Close()
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Translate(context.Background(), "first\nsecond", "en", "zh", []string{"t"})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Sentences) != 2 || response.Sentences[0].Trans != "第一" || response.Sentences[1].Trans != "第二" {
		t.Fatalf("unexpected batch response: %#v", response.Sentences)
	}
}

func TestBaiduTranslatorParsesStringErrorCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error_code":"54003","error_msg":"访问频率受限"}`))
	}))
	defer server.Close()

	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
	if err == nil || !strings.Contains(err.Error(), "百度翻译失败 (54003): 访问频率受限") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBaiduSign(t *testing.T) {
	want := "a1a7461d92e5194c5cae3182b5b24de1"
	if got := baiduSign("2015063000000001", "apple", "65478", "1234567890"); got != want {
		t.Fatalf("baiduSign() = %s, want %s", got, want)
	}
}

func TestBaiduLanguageMapsNorwegianCodes(t *testing.T) {
	for _, code := range []string{"nb", "no", "nn"} {
		if got := baiduLanguage(code); got != "nor" {
			t.Fatalf("baiduLanguage(%q) = %q, want nor", code, got)
		}
	}
}
