package main

import (
	"io"
	"log/slog"
)

// newLogger writes JSON lines with the level in "severity" and the text in "message". Those are
// the names Cloud Logging reads, so `severity>=ERROR` finds app errors there; other log
// collectors read them too.
func newLogger(w io.Writer, level slog.Leveler) *slog.Logger {
	options := &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: renameForCloudLogging,
	}
	return slog.New(slog.NewJSONHandler(w, options))
}

func renameForCloudLogging(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return attr
	}

	switch attr.Key {
	case slog.LevelKey:
		attr.Key = "severity"
		level, ok := attr.Value.Any().(slog.Level)
		if ok {
			attr.Value = slog.StringValue(severity(level))
		}
	case slog.MessageKey:
		attr.Key = "message"
	}
	return attr
}

func severity(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "ERROR"
	case level >= slog.LevelWarn:
		return "WARNING"
	case level >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}
