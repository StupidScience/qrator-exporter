package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

func configureLogging() error {
	level, err := parseLogLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		return err
	}

	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
	return nil
}

func parseLogLevel(rawLevel string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(rawLevel)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid LOG_LEVEL %q, expected debug, info, warn or error", rawLevel)
	}
}
