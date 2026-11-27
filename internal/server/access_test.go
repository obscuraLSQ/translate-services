package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/config"
)

func TestAccessAndBodyLimit(t *testing.T) {
	for _, tt := range []struct {
		auth, body string
		unknown    bool
		status     int
	}{
		{"", "ok", false, 401}, {"Bearer wrong", "ok", false, 401}, {"Bearer TEST-TOKEN", "ok", false, 401},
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

func TestAuthorizationPreflightIsAllowed(t *testing.T) {
	s := &Server{config: &config.Config{Server: config.ServerConfig{AccessToken: "test-token"}}}
	e := echo.New()
	s.echo = e
	s.configureMiddleware()
	s.registerRoutes()

	r := httptest.NewRequest(http.MethodOptions, "/translate/batch", nil)
	r.Header.Set(echo.HeaderOrigin, "https://example.test")
	r.Header.Set(echo.HeaderAccessControlRequestMethod, http.MethodGet)
	r.Header.Set(echo.HeaderAccessControlRequestHeaders, echo.HeaderAuthorization)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, r)

	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want %d", w.Code, http.StatusNoContent)
	}
	if w.Header().Get(echo.HeaderAccessControlAllowHeaders) == "" {
		t.Fatal("preflight did not advertise allowed headers")
	}
}
