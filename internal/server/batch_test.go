package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/cache"
	"github.com/obscuraLSQ/translate-services/internal/config"
	"github.com/obscuraLSQ/translate-services/internal/provider/baidu"
	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/obscuraLSQ/translate-services/internal/translator"
)

type batchTestProvider struct {
	name             string
	calls            int
	q, sl, tl, model string
	response         *translation.BatchResult
}

func (p *batchTestProvider) GetName() string { return p.name }
func (*batchTestProvider) IsAvailable() bool { return true }

// This fixture models Baidu policy explicitly; the HTTP handler has no provider rules.
func (*batchTestProvider) PrepareBatch(texts []string) ([]string, error) {
	return (&baidu.BaiduTranslator{}).PrepareBatch(texts)
}
func (p *batchTestProvider) TranslateBatch(_ context.Context, texts []string, sl, tl, model string) (*translation.BatchResult, error) {
	p.calls++
	p.q, p.sl, p.tl, p.model = strings.Join(texts, "\n"), sl, tl, model
	return translation.CloneBatchResult(p.response), nil
}

func batchTestResponse(texts ...string) *translation.BatchResult {
	r := &translation.BatchResult{SourceLang: "en"}
	for _, text := range texts {
		r.Segments = append(r.Segments, translation.Segment{Text: text})
	}
	return r
}

func requestBatch(t *testing.T, s *Server, payload any, token string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/translate/batch", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, r)
	return w
}

func newBatchTestServer(t *testing.T, cfg *config.Config, service translator.TranslationService) *Server {
	t.Helper()
	s, err := New(cfg, nil, &Dependencies{TranslationService: service})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestKissDefaultBatchProtocol(t *testing.T) {
	p := &batchTestProvider{name: "Baidu", response: batchTestResponse("你好", "世界")}
	s := newBatchTestServer(t, &config.Config{}, p)
	w := requestBatch(t, s, batchRequest{Texts: []string{"<b>hello</b>\n again", "  ", "world", "<br>"}, From: "auto", To: "zh-CN"}, "")
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
	var results []batchTranslation
	if err := json.Unmarshal(w.Body.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 || results[0].Text != "你好" || results[1].Text != "  " || results[2].Text != "世界" || results[3].Text != "<br>" || results[0].Src != "en" {
		t.Fatalf("unexpected mapping: %+v", results)
	}
	if p.q != "hello again\nworld" || p.sl != "auto" || p.tl != "zh-CN" {
		t.Fatalf("upstream request: %+v", p)
	}

}

func TestBatchValidationAndAccess(t *testing.T) {
	p := &batchTestProvider{name: "Baidu", response: batchTestResponse("ok")}
	cfg := &config.Config{Server: config.ServerConfig{AccessToken: "token"}}
	s := newBatchTestServer(t, cfg, p)
	for _, test := range []struct {
		request any
		token   string
		status  int
	}{
		{batchRequest{Texts: []string{"hello"}, To: "zh"}, "", 401},
		{batchRequest{To: "zh"}, "token", 400},
		{batchRequest{Texts: []string{"hello"}, To: "auto"}, "token", 400},
		{batchRequest{Texts: []string{strings.Repeat("x", 2001)}, To: "zh"}, "token", 400},
		{batchRequest{Texts: []string{strings.Repeat("😀", 1501)}, To: "zh"}, "token", 400},
		{map[string]any{"texts": []int{1}, "to": "zh"}, "token", 400},
		{batchRequest{Texts: []string{" \n "}, To: "zh"}, "token", 200},
		{batchRequest{Texts: []string{"hello"}, To: "zh"}, "token", 200},
	} {
		w := requestBatch(t, s, test.request, test.token)
		if w.Code != test.status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, test.status, w.Body)
		}
	}
	if p.calls != 1 || p.sl != "auto" {
		t.Fatalf("calls=%d source=%s", p.calls, p.sl)
	}
	cfg.Server.MaxBodyBytes = 4
	if w := requestBatch(t, s, batchRequest{Texts: []string{"hello"}, To: "zh"}, "token"); w.Code != 413 {
		t.Fatalf("body limit: %d", w.Code)
	}
}

func TestBatchFallbackCachePreservesSegmentsAndRejectsInvalid(t *testing.T) {
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 16)}
	wrap := func(p translator.TranslationService) translator.TranslationService {
		return cache.NewCachedTranslationService(p, store, cache.CachedServiceConfig{Enabled: true})
	}
	text := &batchTestProvider{name: "Baidu", response: batchTestResponse("merged")}
	nmt := &batchTestProvider{name: "BaiduLLM", response: batchTestResponse("merged")}
	llm := &batchTestProvider{name: "BaiduLLM", response: batchTestResponse("llm1", "llm2")}
	chain, err := newBaiduFallbackChain(text, &baiduFallbackServices{nmt: nmt, llm: llm}, wrap)
	if err != nil {
		t.Fatal(err)
	}
	s := newBatchTestServer(t, &config.Config{}, chain)
	request := batchRequest{Texts: []string{"one", "two"}, From: "en", To: "zh"}
	if w := requestBatch(t, s, request, ""); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("missing batch cache write")
	}
	store.mu.Lock()
	if len(store.values) != 1 {
		t.Errorf("invalid tier must not be cached: keys=%d", len(store.values))
	}
	store.mu.Unlock()
	if nmt.model != "nmt" || llm.model != "llm" {
		t.Fatal("batch must preserve fixed model order")
	}
	if w := requestBatch(t, s, request, ""); w.Code != 200 {
		t.Fatalf("cached batch: %d %s", w.Code, w.Body)
	}
	if text.calls != 2 || nmt.calls != 2 || llm.calls != 1 {
		t.Fatalf("calls: text=%d nmt=%d llm=%d", text.calls, nmt.calls, llm.calls)
	}
	// A higher tier remains usable this month after mismatches.
	text.response = batchTestResponse("text1", "text2")
	if w := requestBatch(t, s, request, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "text1") {
		t.Fatalf("text retry: %d %s", w.Code, w.Body)
	}
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("missing text cache write")
	}
	// Corrupt the text batch cache: validation ignores it and calls the real adapter again.
	encoded, _ := json.Marshal(request.Texts)
	key := cache.NewKeyGenerator().Generate("batch-v2-Baidu", string(encoded), "en", "zh", "")
	store.mu.Lock()
	store.values[key] = []byte(`{"src":"en","sentences":[{"trans":"merged"}]}`)
	store.mu.Unlock()
	before := text.calls
	if w := requestBatch(t, s, request, ""); w.Code != 200 {
		t.Fatalf("corrupt cache: %d %s", w.Code, w.Body)
	}
	if text.calls != before+1 {
		t.Fatal("corrupt batch cache was accepted")
	}
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("missing repaired cache write")
	}

}

func TestBatchFinalMismatchReturnsError(t *testing.T) {
	p := &batchTestProvider{name: "Baidu", response: batchTestResponse("merged")}
	s := newBatchTestServer(t, &config.Config{}, p)
	w := requestBatch(t, s, batchRequest{Texts: []string{"one", "two"}, To: "zh"}, "")
	if w.Code != 502 || !strings.Contains(w.Body.String(), "expected 2 segments, got 1") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestBatchSingleTranslatableNodeJoinsAndCaches(t *testing.T) {
	store := &fallbackMemoryCache{values: make(map[string][]byte), writes: make(chan struct{}, 4)}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"from":"en","to":"zh","trans_result":[{"src":"First.","dst":"第一句。"},{"src":"Second.","dst":"第二句。"}]}`))
	}))
	defer upstream.Close()
	p, err := baidu.NewBaiduLLMTranslator(baidu.LLMConfig{AppID: "app", APIKey: "key", BaseURL: upstream.URL, ModelType: "llm"})
	if err != nil {
		t.Fatal(err)
	}
	cached := cache.NewCachedTranslationService(p, store, cache.CachedServiceConfig{Enabled: true})
	s := newBatchTestServer(t, &config.Config{}, cached)
	request := batchRequest{Texts: []string{"<br>", "First. Second.", " "}, From: "en", To: "zh"}
	check := func() {
		t.Helper()
		w := requestBatch(t, s, request, "")
		var result []batchTranslation
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result) != 3 || result[0].Text != "<br>" || result[1].Text != "第一句。\n第二句。" || result[2].Text != " " || result[1].Src != "en" {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
	}
	check()
	select {
	case <-store.writes:
	case <-time.After(2 * time.Second):
		t.Fatal("missing joined batch cache write")
	}
	check()
	if calls.Load() != 1 {
		t.Fatal("cache must preserve the joined node without mutating the provider result")
	}

}

func TestBatchFallbackSharesQuotaCircuit(t *testing.T) {
	text := &quotaTextProvider{}
	nmt := &batchTestProvider{name: "BaiduLLM", response: batchTestResponse("一")}
	llm := &batchTestProvider{name: "BaiduLLM", response: batchTestResponse("llm")}
	chain, err := newBaiduFallbackChain(text, &baiduFallbackServices{nmt: nmt, llm: llm}, func(p translator.TranslationService) translator.TranslationService { return p })
	if err != nil {
		t.Fatal(err)
	}
	s := newBatchTestServer(t, &config.Config{}, chain)
	idea := ideaV1Route + "?query.text=one&query.source_language=en&query.target_language=zh"
	w := httptest.NewRecorder()
	s.echo.ServeHTTP(w, httptest.NewRequest(http.MethodGet, idea, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("IDEA status=%d body=%s", w.Code, w.Body)
	}
	nmt.response = batchTestResponse("一", "二")
	if w := requestBatch(t, s, batchRequest{Texts: []string{"one", "two"}, To: "zh"}, ""); w.Code != 200 {
		t.Fatalf("batch status=%d %s", w.Code, w.Body)
	}
	if text.calls != 1 || nmt.calls != 2 || llm.calls != 0 {
		t.Fatalf("batch fallback text=%d nmt=%d llm=%d", text.calls, nmt.calls, llm.calls)
	}
}
