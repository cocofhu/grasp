package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

const accessKey = "grasp.access"

type access struct {
	base               *zerolog.Logger
	logger             zerolog.Logger
	panicked, upgraded bool
}

// Only a verified pool caller may link this hop to an existing request.
// Probes, rejected calls and local installations without keys keep a local ID.
func inheritRequestID(c *gin.Context) {
	v, _ := c.Get(accessKey)
	a, ok := v.(*access)
	if !ok {
		return
	}
	values := c.Request.Header.Values(link.RequestIDHeader)
	if len(values) != 1 || len(values[0]) != 36 {
		return
	}
	id, err := uuid.Parse(values[0])
	if err == nil && id.Version() == 4 && id.Variant() == uuid.RFC4122 && id.String() == values[0] {
		a.bind(c, values[0])
	}
}

func (a *access) bind(c *gin.Context, id string) {
	a.logger = a.base.With().Str("request_id", id).Logger()
	ctx := link.WithRequestID(c.Request.Context(), id)
	c.Request = c.Request.WithContext(a.logger.WithContext(ctx))
	c.Header(link.RequestIDHeader, id)
}

func requestLogger() gin.HandlerFunc { return accessLogger(&log.Logger) }
func accessLogger(base *zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		a := &access{base: base}
		c.Set(accessKey, a)
		a.bind(c, uuid.NewString())
		c.Next()
		status := c.Writer.Status()
		level, outcome := zerolog.InfoLevel, "completed"
		switch {
		case a.panicked:
			level, outcome = zerolog.ErrorLevel, "panic"
		case a.upgraded:
			status, outcome = http.StatusSwitchingProtocols, "upgraded"
		case status >= 500:
			level, outcome = zerolog.ErrorLevel, "server_error"
		case status >= 400:
			level, outcome = zerolog.WarnLevel, "rejected"
		case c.FullPath() == "/healthz" && status == http.StatusOK:
			level = zerolog.DebugLevel
		}
		path, method := c.FullPath(), c.Request.Method
		if path == "" {
			path, method = "unmatched", "OTHER"
		}
		a.logger.WithLevel(level).Str("event", "http.request").Str("method", method).
			Str("path", path).Int("status", status).Str("outcome", outcome).
			Int64("cost_ms", time.Since(start).Milliseconds()).Int("body_bytes", c.Writer.Size()).Msg("http request")
	}
}

func recoverLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				if value, ok := c.Get(accessKey); ok {
					value.(*access).panicked = true
				}
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
		}()
		c.Next()
	}
}
