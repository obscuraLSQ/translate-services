package translator

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

func TestBaiduTranslatorRejectsOversizedText(t *testing.T) {
	service, err := NewBaiduTranslator(BaiduConfig{AppID: "app", AppKey: "key"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Translate(context.Background(), strings.Repeat("a", maxBaiduQueryBytes+1), "en", "zh", nil)
	if err == nil {
		t.Fatal("expected oversized text error")
	}
}

func TestBaiduSign(t *testing.T) {
	want := "a1a7461d92e5194c5cae3182b5b24de1"
	if got := baiduSign("2015063000000001", "apple", "65478", "1234567890"); got != want {
		t.Fatalf("baiduSign() = %s, want %s", got, want)
	}
}
