package middleware

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestHidePath(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(HidePath(slog.NewJSONHandler(&logs, nil))).With("tenant_id", "t")

	logger.Error("failed", "method", "GET", "path", "/g/secret-token", "type", "x")

	if got := logs.String(); strings.Contains(got, "secret-token") || !strings.Contains(got, `"tenant_id":"t","method":"GET","type":"x"`) {
		t.Errorf("got %s", got)
	}
}
