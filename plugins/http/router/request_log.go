package router

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

type panicKey struct{}

// Retain function names for diagnosis without dumping headers, arguments,
// request contents or the recovered value.
func recordPanic(c *gin.Context, _ any) {
	var pcs [20]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	var stack []string
	for {
		frame, more := frames.Next()
		stack = append(stack, fmt.Sprintf("%s:%d", frame.Function, frame.Line))
		if !more {
			break
		}
	}
	c.Set(panicKey{}, stack)
	c.AbortWithStatus(http.StatusInternalServerError)
}

// Keep the response writer intact for upgrades, streaming and binary files.
// A browser-provided identifier must never join unrelated server requests.
func errorLogger() gin.HandlerFunc { return requestLogger(&log.Logger) }

func requestLogger(base *zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		id := uuid.NewString()
		lg := base.With().Str("request_id", id).Logger()
		c.Header("X-Request-ID", id)
		ctx := gateway.WithRequestID(c.Request.Context(), id)
		c.Request = c.Request.WithContext(lg.WithContext(ctx))
		c.Next()
		logCompletion(c, &lg, time.Since(start))
	}
}

func clientDisconnected(c *gin.Context) bool {
	if len(c.Errors) == 0 {
		return false
	}
	for _, cause := range c.Errors {
		if !errors.Is(cause.Err, syscall.EPIPE) && !errors.Is(cause.Err, syscall.ECONNRESET) &&
			!errors.Is(cause.Err, http.ErrAbortHandler) && !errors.Is(cause.Err, context.Canceled) {
			return false
		}
	}
	return true
}

func requestMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPost,
		http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodTrace, http.MethodConnect:
		return method
	}
	return "OTHER"
}

func logCompletion(c *gin.Context, lg *zerolog.Logger, elapsed time.Duration) {
	path := c.FullPath()
	if path == "" {
		path = "unmatched"
	}
	method, status := requestMethod(c.Request.Method), c.Writer.Status()
	value, _ := c.Get(panicKey{})
	stack, _ := value.([]string)
	level, outcome := zerolog.DebugLevel, "completed"
	switch {
	case len(stack) != 0:
		level, outcome = zerolog.ErrorLevel, "panic"
	case status >= http.StatusInternalServerError:
		level, outcome = zerolog.ErrorLevel, "server_error"
	case status >= http.StatusBadRequest:
		level, outcome = zerolog.InfoLevel, "rejected"
		if status == http.StatusConflict || status == http.StatusTooManyRequests || status == http.StatusPreconditionFailed {
			level = zerolog.WarnLevel
		}
	case clientDisconnected(c):
		level, outcome = zerolog.InfoLevel, "disconnected"
	case len(c.Errors) != 0:
		level, outcome = zerolog.WarnLevel, "handler_error"
	default:
		policy := accessPolicy(method, path)
		if policy == accessWrite || policy == accessRead && elapsed >= 2*time.Second && !c.IsWebsocket() &&
			!strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream") {
			level = zerolog.InfoLevel
		}
	}
	ev := lg.WithLevel(level)
	if !ev.Enabled() {
		return
	}
	ev.Str("event", "http.request").Str("method", method).Str("path", path).
		Int("status", status).Int64("cost_ms", elapsed.Milliseconds()).Str("outcome", outcome)
	if key, ok := c.Get(apperr.ResponseCodeKey{}); ok {
		if code, ok := key.(apperr.Code); ok && apperr.Registered(code) {
			ev.Str("error_code", string(code)).Str("error_kind", string(code.Kind()))
		}
	}
	if len(stack) != 0 {
		ev.Strs("stack", stack)
	}
	if cause := c.Errors.Last(); cause != nil {
		ev.Str("error_type", fmt.Sprintf("%T", cause.Err))
	}
	ev.Msg("http request")
}

// All failures are recorded. The policy below only controls successful requests.
const (
	accessWrite = "summary"
	accessRead  = "slow-read"
	accessQuiet = "errors-only"
)

func accessPolicy(method, path string) string {
	if path == "/api/health" || path == "/api/live" || !(strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/embed-api/")) {
		return accessQuiet
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return accessWrite
	default:
		return accessRead
	}
}
