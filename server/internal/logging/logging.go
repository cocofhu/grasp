// Package logging configures the process-wide structured logger.
//
// Logging shape:
//   - single-line JSON to stdout
//   - fixed fields: level (lowercase), msg, ts (RFC3339Nano)
//   - high-cardinality values (run_id, node_id, trace_id, ...) are JSON
//     fields, never stream labels
//   - LOG_PRETTY=1 switches to a human console writer for local dev only
//
// Secrets (tokens, credentials, Authorization) must never be passed as
// fields; callers are responsible for redaction at the call site.
package logging

import (
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

var diagnosticSink atomic.Pointer[func([]byte)]

// SetDiagnosticSink observes the JSON form even when console formatting is
// enabled. The observer must copy anything it retains and return promptly.
func SetDiagnosticSink(sink func([]byte)) (remove func()) {
	diagnosticSink.Store(&sink)
	return func() { diagnosticSink.CompareAndSwap(&sink, nil) }
}

type diagnosticLogWriter struct{ io.Writer }

func (w diagnosticLogWriter) Write(p []byte) (int, error) {
	if sink := diagnosticSink.Load(); sink != nil {
		(*sink)(p)
	}
	return w.Writer.Write(p)
}

// Setup builds the global logger and returns it. Production emits JSON
// (the only shape log-center / Promtail can parse); LOG_PRETTY=1 flips
// to a console writer for readability during local development.
func Setup() zerolog.Logger {
	zerolog.TimeFieldFormat = time.RFC3339Nano
	zerolog.TimestampFieldName = "ts"
	zerolog.LevelFieldName = "level"
	zerolog.MessageFieldName = "msg"

	level := parseLevel(os.Getenv("LOG_LEVEL"))
	zerolog.SetGlobalLevel(level)

	var out io.Writer = os.Stdout
	if strings.TrimSpace(os.Getenv("LOG_PRETTY")) == "1" {
		out = zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: time.RFC3339}
	}
	lg := zerolog.New(diagnosticLogWriter{out}).With().Timestamp().Str("svc", "approving").Logger()
	zerolog.DefaultContextLogger = &lg
	log.Logger = lg
	return lg
}

func parseLevel(raw string) zerolog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return zerolog.DebugLevel
	case "warn":
		return zerolog.WarnLevel
	case "error":
		return zerolog.ErrorLevel
	default:
		return zerolog.InfoLevel
	}
}
