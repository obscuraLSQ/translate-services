package server

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

func (s *Server) accessControl(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		token := strings.TrimSpace(s.config.Server.AccessToken)
		if token == "" || c.Path() == "/healthz" || isIdeaTranslationRoute(c) {
			return next(c)
		}
		parts := strings.Fields(c.Request().Header.Get("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return echo.ErrUnauthorized
		}
		actual, expected := sha256.Sum256([]byte(parts[1])), sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
			return echo.ErrUnauthorized
		}
		return next(c)
	}
}

// 在解码之前读取有界体，这样JSON/表单解析器就无法隐藏大小错误。
func (s *Server) limitRequestBody(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		r := c.Request()
		limit := s.config.Server.GetMaxBodyBytes()
		if r.ContentLength > limit {
			return echo.ErrStatusRequestEntityTooLarge
		}
		if r.Body != nil {
			body := http.MaxBytesReader(c.Response(), r.Body, limit)
			data, err := io.ReadAll(body)
			_ = body.Close()
			if err != nil {
				return echo.ErrStatusRequestEntityTooLarge
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
		}
		return next(c)
	}
}
