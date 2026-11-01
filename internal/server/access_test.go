package server

import (
	"encoding/json"
	"github.com/XgzK/translate-services/internal/config"
	"github.com/labstack/echo/v4"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeValidation(t *testing.T) {
	for _, tt := range []struct {
		q, sl, tl string
		valid     bool
	}{
		{"hello", "auto", "en", true},
		{strings.Repeat("中", 6000), "en", "zh", true},
		{strings.Repeat("中", 6001), "en", "zh", false},
		{" ", "en", "zh", false}, {"hello", "", "zh", false},
		{"hello", "en", "", false}, {"hello", "en", " AUTO ", false},
	} {
		data, _ := json.Marshal(translateRequest{Q: tt.q, SL: tt.sl, TL: tt.tl})
		r := httptest.NewRequest("POST", "/", strings.NewReader(string(data)))
		r.Header.Set("Content-Type", "application/json")
		c := echo.New().NewContext(r, httptest.NewRecorder())
		_, err := (&Server{}).decodeTranslateRequest(c)
		if (err == nil) != tt.valid {
			t.Fatalf("valid=%v err=%v", tt.valid, err)
		}
	}
}

func TestAccessAndBodyLimit(t *testing.T) {
	for _, tt := range []struct {
		auth, body string
		unknown    bool
		status     int
	}{
		{"", "ok", false, 401}, {"Bearer wrong", "ok", false, 401},
		{"Bearer test-token", "1234", false, 200},
		{"Bearer test-token", "12345", false, 413},
		{"Bearer test-token", "12345", true, 413},
	} {
		s := &Server{config: &config.Config{Server: config.ServerConfig{AccessToken: "test-token", MaxBodyBytes: 4}}}
		e := echo.New()
		e.Use(s.accessControl, s.limitRequestBody)
		e.POST("/", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
		r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
		r.Header.Set("Authorization", tt.auth)
		if tt.unknown {
			r.ContentLength = -1
		}
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		if w.Code != tt.status {
			t.Fatalf("got %d want %d", w.Code, tt.status)
		}
	}
}
