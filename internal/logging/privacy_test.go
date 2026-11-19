package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/obscuraLSQ/translate-services/internal/translation"
	"github.com/rs/zerolog"
)

type codedError struct{}

func (codedError) Error() string      { panic("log must not format error messages") }
func (codedError) LogErrorCode() int  { return 54004 }
func (codedError) LogHTTPStatus() int { return 503 }

func TestErrorFieldsNeverFormatsMessages(t *testing.T) {
	for _, test := range []struct {
		err  error
		kind string
	}{
		{errors.New("PRIVATE_BODY PRIVATE_KEY"), "upstream_error"},
		{&url.Error{Op: "Post", URL: "https://PRIVATE_KEY@example.test?q=PRIVATE_BODY", Err: context.DeadlineExceeded}, "timeout"},
		{fmt.Errorf("PRIVATE_BODY: %w", context.Canceled), "canceled"},
		{fmt.Errorf("PRIVATE_BODY: %w", translation.ErrBatchResult), "invalid_result"},
		{codedError{}, "provider_error"},
	} {
		var out bytes.Buffer
		logger := zerolog.New(&out)
		ErrorFields(logger.Warn(), test.err).Msg("failure")
		if strings.Contains(out.String(), "PRIVATE_") {
			t.Fatal("error content leaked")
		}
		var event map[string]any
		if err := json.Unmarshal(out.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event["error_kind"] != test.kind {
			t.Fatalf("event=%v", event)
		}
		if test.kind == "provider_error" && (event["provider_code"] != float64(54004) || event["upstream_status"] != float64(503)) {
			t.Fatalf("missing numeric diagnostics: %v", event)
		}
	}
}

func TestLabelOmitsUnboundedAndStructuredText(t *testing.T) {
	for _, value := range []string{"en", "zh-CN", "nmt", "gpt-4o-mini", ""} {
		if Label(value) != value {
			t.Fatalf("valid label changed: %q", value)
		}
	}
	for _, value := range []string{"https://example.test?key=secret", "private sentence", strings.Repeat("x", 65), "私密内容"} {
		if Label(value) != "other" {
			t.Fatal("arbitrary text accepted")
		}
	}
}
