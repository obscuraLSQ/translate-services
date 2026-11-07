package translator

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBaiduLLMTranslatorRequest(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" || r.Header.Get("X-API-Key") != "" || r.Header.Get("api-key") != "" {
			t.Fatalf("unexpected API key headers")
		}
		body, _ := io.ReadAll(r.Body)
		for _, want := range []string{`"appid":"app"`, `"q":"hello"`, `"from":"en"`, `"to":"zh"`, `"model_type":"llm"`, `"reference":"glossary"`} {
			if !strings.Contains(string(body), want) {
				t.Fatalf("request body %s missing %s", body, want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"trans_result":[{"src":"hello","dst":"你好"}]}`))
	}))
	defer ts.Close()
	service, err := NewBaiduLLMTranslator(BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: ts.URL, ModelType: "llm", Reference: "glossary"})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	service.markRequest()
	if delay := service.nextRequest.Sub(before); delay < 100*time.Millisecond || delay >= time.Second {
		t.Fatalf("LLM translation delay = %s, want about 100ms", delay)
	}
	resp, err := service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
	if err != nil || len(resp.Sentences) != 1 || resp.Sentences[0].Trans != "你好" {
		t.Fatalf("response = %#v, err=%v", resp, err)
	}
}

func TestBaiduLLMTranslatorMapsGoogleChineseCode(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"to":"zh"`) {
			t.Fatalf("request body %s missing normalized Chinese target", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"trans_result":[{"src":"hello","dst":"你好"}]}`))
	}))
	defer ts.Close()

	service, err := NewBaiduLLMTranslator(BaiduLLMConfig{AppID: "app", APIKey: "key", BaseURL: ts.URL, ModelType: "llm"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Translate(context.Background(), "hello", "en", "zh-CN", []string{"t"}); err != nil {
		t.Fatalf("translate: %v", err)
	}
}

func TestBaiduLLMCacheKeyUsesConfiguredModel(t *testing.T) {
	service, err := NewBaiduLLMTranslator(BaiduLLMConfig{
		AppID: "app", APIKey: "key", BaseURL: "https://example.test", ModelType: "llm",
	})
	if err != nil {
		t.Fatal(err)
	}
	variants := service.CacheKeyVariants("<b>hello</b>", "en", "zh", "")
	if len(variants) != 1 || variants[0].Text != "hello" || variants[0].Model != "llm" {
		t.Fatalf("cache variants = %#v", variants)
	}
}
