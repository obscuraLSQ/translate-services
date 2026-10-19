package translator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBaiduTranslatorWithAccessToken(t *testing.T) {
	var gotToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("access_token")
		if r.URL.Path != "/rpc/2.0/mt/texttrans/v2" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if request["from"] != "en" || request["to"] != "zh" || request["q"] != "hello" {
			t.Fatalf("unexpected request: %#v", request)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"from": "en", "to": "zh",
				"trans_result": []map[string]string{{"src": "hello", "dst": "你好"}},
			},
		})
	}))
	defer server.Close()

	service, err := NewBaiduTranslator(BaiduConfig{AccessToken: "token", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Translate(context.Background(), "hello", "en", "zh-CN", []string{"t"})
	if err != nil {
		t.Fatal(err)
	}
	if gotToken != "token" || response.Src != "en" || len(response.Sentences) != 1 || response.Sentences[0].Trans != "你好" {
		t.Fatalf("unexpected response: token=%q response=%#v", gotToken, response)
	}
}

func TestBaiduTranslatorFetchesTokenOnce(t *testing.T) {
	tokenRequests := 0
	translationRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/2.0/token":
			tokenRequests++
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "issued", "expires_in": 3600})
		case "/rpc/2.0/mt/texttrans/v2":
			translationRequests++
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"from": "en", "trans_result": []map[string]string{{"src": "a", "dst": "甲"}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", SecretKey: "secret", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := service.Translate(context.Background(), "a", "en", "zh", nil); err != nil {
			t.Fatal(err)
		}
	}
	if tokenRequests != 1 || translationRequests != 2 {
		t.Fatalf("token requests=%d translation requests=%d", tokenRequests, translationRequests)
	}
}

func TestBaiduTranslatorRejectsOversizedText(t *testing.T) {
	service, err := NewBaiduTranslator(BaiduConfig{AccessToken: "token"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Translate(context.Background(), strings.Repeat("a", maxBaiduQueryBytes+1), "en", "zh", nil)
	if err == nil {
		t.Fatal("expected oversized text error")
	}
}
