package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNewLoggerFormat(t *testing.T) {
	t.Run("production uses JSON", func(t *testing.T) {
		var buf bytes.Buffer
		log := newLogger("production", &buf)
		log.Info("migration applied")

		var entry map[string]any
		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("expected JSON log line, got %q: %v", buf.String(), err)
		}
		if entry["msg"] != "migration applied" {
			t.Errorf("msg = %v, want %q", entry["msg"], "migration applied")
		}
	})

	t.Run("development uses text", func(t *testing.T) {
		var buf bytes.Buffer
		log := newLogger("development", &buf)
		log.Info("migration applied")

		out := buf.String()
		if strings.HasPrefix(strings.TrimSpace(out), "{") {
			t.Fatalf("expected text log line in development, got JSON: %q", out)
		}
		if !strings.Contains(out, "migration applied") {
			t.Errorf("log line %q does not contain message", out)
		}
	})
}
