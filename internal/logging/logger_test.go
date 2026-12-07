package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNewJSONLoggerHonorsLevel(t *testing.T) {
	var output bytes.Buffer
	logger := New("warn", "json", &output)
	logger.Info("hidden message")
	logger.Warn("database query failed", "schema", "public")

	if strings.Contains(output.String(), "hidden message") {
		t.Fatal("info message should be filtered at warn level")
	}
	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatalf("expected one JSON log entry, got %q: %v", output.String(), err)
	}
	if entry["msg"] != "database query failed" || entry["schema"] != "public" {
		t.Fatalf("unexpected structured log entry: %#v", entry)
	}
}

func TestNewTextLogger(t *testing.T) {
	var output bytes.Buffer
	New("debug", "text", &output).Debug("request completed", "status", 200)
	if !strings.Contains(output.String(), "msg=\"request completed\"") || !strings.Contains(output.String(), "status=200") {
		t.Fatalf("unexpected text log output: %q", output.String())
	}
}
