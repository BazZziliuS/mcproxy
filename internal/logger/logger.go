package logger

import (
	"io"
	"log/slog"
	"os"
)

// Init configures the global structured logger.
// If logFile is non-empty, output goes to the file (and io.Closer is returned).
// Otherwise output goes to stderr.
func Init(logFile string) (io.Closer, error) {
	var w io.Writer = os.Stderr
	var closer io.Closer

	if logFile != "" {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			return nil, err
		}
		w = f
		closer = f
	}

	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})
	slog.SetDefault(slog.New(handler))

	return closer, nil
}

// Convenience wrappers around slog.Default().

func Info(msg string, args ...any)  { slog.Info(msg, args...) }
func Warn(msg string, args ...any)  { slog.Warn(msg, args...) }
func Error(msg string, args ...any) { slog.Error(msg, args...) }
