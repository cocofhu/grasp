package router

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestRequestLogCorrelation(t *testing.T) {
	var out bytes.Buffer
	logger := zerolog.New(&out).With().Str("svc", "grasp").Logger()
	r := gin.New()
	r.Use(requestLogger(&logger), gin.CustomRecoveryWithWriter(nil, recordPanic))
	write := (&handlers.Handlers{}).APIErrorWriter()
	r.POST("/api/conversations/:id", func(c *gin.Context) {
		log.Ctx(c.Request.Context()).Warn().Str("event", "workspace.snapshot").Msg("test")
		write(c, apperr.New(http.StatusConflict, apperr.RequestConflict, "private-message", map[string]any{"reason": "private-value"}))
	})
	var prev string
	for range 2 {
		out.Reset()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/conversations/private-id?key=private-query", strings.NewReader("private-text"))
		req.Header.Set("X-Request-ID", "private-header")
		req.Header.Set("Authorization", "Bearer private-token")
		req.Header.Set("Cookie", "user=private-user")
		r.ServeHTTP(w, req)
		id := w.Header().Get("X-Request-ID")
		if w.Code != 409 || uuid.Validate(id) != nil || id == prev || !strings.Contains(w.Body.String(), "private-message") {
			t.Fatalf("unexpected response %d %s %s", w.Code, id, w.Body)
		}
		prev = id
		if strings.Contains(out.String(), "private-") || bytes.Count(out.Bytes(), []byte("\n")) != 2 {
			t.Fatalf("unexpected logs: %s", out.String())
		}
		dec := json.NewDecoder(&out)
		for _, event := range []string{"workspace.snapshot", "http.request"} {
			var fields map[string]any
			if err := dec.Decode(&fields); err != nil || fields["request_id"] != id || fields["event"] != event || fields["svc"] != "grasp" {
				t.Fatalf("correlation failed: %v %v", fields, err)
			}
			if event == "http.request" && (fields["error_code"] != string(apperr.RequestConflict) || fields["status"] != float64(409) ||
				fields["level"] != "warn" || fields["path"] != "/api/conversations/:id" || fields["cost_ms"] == nil) {
				t.Fatalf("wrong response metadata: %v", fields)
			}
		}
	}
}

func TestRequestLogOutcomes(t *testing.T) {
	var out bytes.Buffer
	logger := zerolog.New(&out).Level(zerolog.InfoLevel)
	r := gin.New()
	r.Use(requestLogger(&logger), gin.CustomRecoveryWithWriter(nil, recordPanic))
	r.GET("/api/:id", func(c *gin.Context) {
		switch c.Param("id") {
		case "panic":
			panic("private-panic")
		case "error":
			(&handlers.Handlers{}).APIErrorWriter()(c, errors.New("private-database"))
		case "disconnect":
			_ = c.Error(fmt.Errorf("private-url: %w", syscall.EPIPE))
		case "bad":
			c.AbortWithStatus(http.StatusBadRequest)
		}
	})
	r.POST("/api/write", func(c *gin.Context) { c.Status(http.StatusCreated) })
	for _, tc := range []struct {
		method, path, level, outcome string
		status                       int
	}{
		{"GET", "/api/panic", "error", "panic", 500},
		{"GET", "/api/error", "error", "server_error", 500},
		{"GET", "/api/disconnect", "info", "disconnected", 200},
		{"GET", "/api/bad", "info", "rejected", 400},
		{"GET", "/private-path", "info", "rejected", 404},
		{"GET", "/api/read", "", "", 200},
		{"POST", "/api/write", "info", "completed", 201},
	} {
		out.Reset()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || strings.Contains(out.String(), "private-") {
			t.Fatalf("%s: %d, %s", tc.path, w.Code, out.String())
		}
		if tc.level == "" && out.Len() == 0 {
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal(out.Bytes(), &fields); err != nil || fields["level"] != tc.level || fields["outcome"] != tc.outcome {
			t.Fatalf("%s: wrong log %s", tc.path, out.String())
		}
	}
}

func TestRequestLogSlowReads(t *testing.T) {
	for _, tc := range []struct {
		path, mime string
		emit       bool
	}{
		{"/api/health", "", false}, {"/api/live", "", false},
		{"/api/feed", "text/event-stream; charset=utf-8", false},
		{"/api/normal", "application/json", true},
	} {
		var out bytes.Buffer
		lg := zerolog.New(&out).Level(zerolog.InfoLevel)
		r := gin.New()
		r.GET(tc.path, func(c *gin.Context) {
			c.Header("Content-Type", tc.mime)
			logCompletion(c, &lg, 3*time.Second)
		})
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tc.path, nil))
		if (out.Len() != 0) != tc.emit {
			t.Fatalf("%s: wrong log %s", tc.path, out.String())
		}
	}
}
