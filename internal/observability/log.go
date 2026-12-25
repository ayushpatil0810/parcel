// Package observability configures TaskForge's operational endpoints and logging.
package observability

import (
	"errors"
	"io"
	"log/slog"
)

// Logger creates a structured JSON logger for a command.
func Logger(output io.Writer, setting string) (*slog.Logger, error) {
	level := slog.LevelInfo
	if setting != "" {
		if err := level.UnmarshalText([]byte(setting)); err != nil {
			return nil, errors.New("LOG_LEVEL must be a valid slog level")
		}
	}
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})), nil
}
