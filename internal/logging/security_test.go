package logging_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/long45343/TextCascade-Server/internal/logging"
)

func TestHandlerEscapesControlCharsAndSpacesInFields(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(logging.NewHandlerWithWriter(&buf))

	logging.SecurityEvent(logger, "login",
		logging.Field{Key: "username", Value: "alice\n2026-12-17T00:00:00Z info security_event login success=true"},
		logging.Field{Key: "ip", Value: "1.2.3.4"},
		logging.Field{Key: "success", Value: false})

	out := buf.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	assert.Len(t, lines, 1, "log entry must remain single-line")
	assert.Contains(t, out, `username="alice\n2026-12-17T00:00:00Z info security_event login success=true"`)
	assert.Contains(t, out, "ip=1.2.3.4")
	assert.Contains(t, out, "success=false")
}

func TestHandlerPreservesPlainFieldsUnquoted(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(logging.NewHandlerWithWriter(&buf))

	logging.SecurityEvent(logger, "login",
		logging.Field{Key: "username", Value: "alice"},
		logging.Field{Key: "ip", Value: "1.2.3.4"},
		logging.Field{Key: "success", Value: true})

	out := strings.TrimSpace(buf.String())
	assert.Contains(t, out, "info security_event login ip=1.2.3.4 success=true username=alice")
}
