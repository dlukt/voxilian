package observe

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestDiagnosticsFilter(t *testing.T) {
	const secret = "MUST-NOT-BE-LOGGED"
	var buf bytes.Buffer
	if _, err := NewLogger(&buf, secret); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("echoed invalid setting")
	}
	l, err := NewLogger(&buf, "info")
	if err != nil {
		t.Fatal(err)
	}
	l.With("PG_DSN", secret).Error("access check failed",
		"err", fmt.Errorf("upstream: %w", errors.New(secret)),
		"other", errors.New(secret), "session", 7,
		slog.Group("remote", "access_token", secret, "Authorization", secret, "request_body", secret, "password", secret, "status", 503))
	if strings.Contains(buf.String(), secret) || !strings.Contains(buf.String(), "access check failed") || !strings.Contains(buf.String(), `"session":7`) || !strings.Contains(buf.String(), `"status":503`) {
		t.Fatal("logged payload or lost safe diagnostic context")
	}
}
