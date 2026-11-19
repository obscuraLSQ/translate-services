package logging

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

// Label only logs bounded identifiers, never arbitrary request or upstream text.
func Label(value string) string {
	if value == "" {
		return ""
	}
	if len(value) > 64 {
		return "other"
	}
	for _, ch := range value {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') || strings.ContainsRune("-_.:", ch)) {
			return "other"
		}
	}
	return value
}

// ErrorFields deliberately never calls Error(): messages may echo text or credentials.
func ErrorFields(event *zerolog.Event, err error) *zerolog.Event {
	if err == nil {
		return event
	}
	kind := "upstream_error"
	switch {
	case errors.Is(err, context.Canceled):
		kind = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		kind = "timeout"
	case errors.Is(err, translation.ErrBatchResult):
		kind = "invalid_result"
	default:
		var network net.Error
		var syntax *json.SyntaxError
		var valueType *json.UnmarshalTypeError
		if errors.As(err, &network) {
			kind = "network"
			if network.Timeout() {
				kind = "timeout"
			}
		} else if errors.As(err, &syntax) || errors.As(err, &valueType) {
			kind = "invalid_response"
		}
	}
	var code interface{ LogErrorCode() int }
	if errors.As(err, &code) {
		kind = "provider_error"
		event.Int("provider_code", code.LogErrorCode())
	}
	var status interface{ LogHTTPStatus() int }
	if errors.As(err, &status) {
		event.Int("upstream_status", status.LogHTTPStatus())
	}
	return event.Str("error_kind", kind)
}

func FromContext(ctx context.Context, fallback *zerolog.Logger) *zerolog.Logger {
	if ctx != nil {
		logger := zerolog.Ctx(ctx)
		if logger.GetLevel() != zerolog.Disabled || fallback == nil {
			return logger
		}
	}
	if fallback != nil {
		return fallback
	}
	logger := zerolog.Nop()
	return &logger
}

// UpstreamResult records actual provider responses; batch validation happens afterwards.
func UpstreamResult(ctx context.Context, provider, model string, chars, segments int, started time.Time, err error) {
	logger := FromContext(ctx, nil)
	event := logger.Info()
	if err != nil {
		event = ErrorFields(logger.Warn(), err)
	}
	event.Str("provider", provider).Str("model", Label(model)).
		Int("input_chars", chars).Int("returned_segments", segments).
		Int64("duration_ms", time.Since(started).Milliseconds()).Bool("success", err == nil).
		Msg("upstream_response")
}
