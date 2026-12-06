package logging

// logLevel names the explicit LOG_LEVEL overrides.
//
//grasp:enum
type logLevel string

const (
	logLevelDebug logLevel = "debug"
	logLevelWarn  logLevel = "warn"
	logLevelError logLevel = "error"
)
