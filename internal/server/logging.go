package server

import (
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/logging"
	"github.com/rs/zerolog"
)

func (s *Server) translationLog(c echo.Context, event *zerolog.Event, handler, sl, tl, model string, started time.Time) *zerolog.Event {
	return event.Str("request_id", requestLogID(c)).
		Str("handler", handler).Str("provider", logging.Label(s.translationService.GetName())).
		Str("requested_sl", logging.Label(sl)).Str("requested_tl", logging.Label(tl)).
		Str("requested_model", logging.Label(model)).
		Int64("duration_ms", time.Since(started).Milliseconds())
}

func requestLogID(c echo.Context) string {
	id, _ := c.Get("log_request_id").(string)
	return id
}

func countBatchChars(texts []string) int {
	count := 0
	for _, text := range texts {
		count += utf8.RuneCountInString(text)
	}
	return count
}

func safeRoute(c echo.Context) string {
	if c.Path() == "" {
		return "unmatched"
	}
	return c.Path()
}
