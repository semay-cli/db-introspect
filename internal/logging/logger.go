package logging

import (
	"io"
	"log/slog"
	"strings"
)

// New creates the application's structured logger. The caller chooses the
// destination so embedded applications can redirect logs, while the
// standalone service uses os.Stdout.
func New(level, format string, output io.Writer) *slog.Logger {
	if output == nil {
		output = io.Discard
	}

	options := &slog.HandlerOptions{
		Level:     parseLevel(level),
		AddSource: true,
	}
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		return slog.New(slog.NewJSONHandler(output, options))
	}
	return slog.New(slog.NewTextHandler(output, options))
}

func parseLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
