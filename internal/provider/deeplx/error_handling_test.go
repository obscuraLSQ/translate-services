package deeplx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslationMethodsReturnErrorInsteadOfSourceTextWhenUpstreamFails(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
	}))
	defer upstream.Close()

	service, err := NewGoogleTranslatorWithConfig(&Config{
		APIKey: "sk-local-test", BaseURL: upstream.URL, Timeout: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("neutral text", func(t *testing.T) {
		result, err := service.TranslateText(context.Background(), "hello", "en", "zh", "")
		if err == nil || result != nil {
			t.Fatalf("result=%+v err=%v, want nil result and upstream error", result, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "translation failed") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("legacy adapter", func(t *testing.T) {
		result, err := service.Translate(context.Background(), "hello", "en", "zh", []string{"t"})
		if err == nil || result != nil {
			t.Fatalf("result=%+v err=%v, want nil result and upstream error", result, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "translation failed") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
