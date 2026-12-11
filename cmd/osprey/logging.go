package main

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
)

func lg(component string) *slog.Logger {
	return slog.Default().With("comp", component)
}

func setupLogging(level, file string) (func(), error) {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn", "warning":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}

	var w io.Writer = os.Stderr
	closer := func() {}
	if file != "" {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		w = io.MultiWriter(os.Stderr, f)
		closer = func() { f.Close() }
	}

	h := slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: lv,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				a.Value = slog.StringValue(a.Value.Time().Format("2006-01-02 15:04:05.000"))
			}
			return a
		},
	})
	slog.SetDefault(slog.New(h))
	return closer, nil
}

// hides passwords before they reach logs or errors
func redact(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		switch {
		case i > 0 && args[i-1] == "password":
			out[i] = "***"
		default:
			out[i] = a
		}
	}
	return strings.Join(out, " ")
}

func rd(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
