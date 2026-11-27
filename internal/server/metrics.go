package server

import (
	"time"

	"github.com/labstack/echo/v4"
	"github.com/obscuraLSQ/translate-services/internal/metrics"
)

// Run outside authentication/recovery so rejected requests and recovered panics
// have the final HTTP status. Only router templates, never raw URLs, are labels.
func monitorRequests(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.Path() == "/metrics" || c.Path() == "/healthz" {
			return next(c)
		}
		started := time.Now()
		err := next(c)
		if err != nil {
			c.Error(err)
		}
		metrics.ObserveHTTP(safeRoute(c), c.Request().Method, c.Response().Status, time.Since(started))
		return nil
	}
}
