package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sandbox-gateway/internal/config"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/cocofhu/grasp/link"
)

func TestGatewayRequestCorrelation(t *testing.T) {
	var out bytes.Buffer
	logger := zerolog.New(&out).With().Str("svc", "sandbox-gateway").Logger().Level(zerolog.InfoLevel)
	r := gin.New()
	r.Use(accessLogger(&logger), recoverLogger())
	r.GET("/healthz", func(c *gin.Context) {
		if c.Query("fail") == "true" {
			c.Status(http.StatusServiceUnavailable)
		}
	})
	r.POST("/api/v1/sandboxes/:id/stream", APIKeyAuth([]string{"test-key"}), func(c *gin.Context) {
		req := httptest.NewRequestWithContext(c.Request.Context(), http.MethodPost, "/forward", nil)
		link.SetRequestID(req)
		if req.Header.Get(link.RequestIDHeader) != c.Writer.Header().Get(link.RequestIDHeader) || len(req.Header) != 1 {
			t.Error("incorrect headers for forwarded request")
		}
		c.Status(http.StatusConflict)
	})
	for _, path := range []string{"/healthz", "/healthz?fail=true", "/api/v1/sandboxes/12345678-abc/stream", "/api/v1/sandboxes/private-name/stream"} {
		out.Reset()
		method, id := http.MethodPost, uuid.NewString()
		if strings.HasPrefix(path, "/healthz") {
			method = http.MethodGet
		}
		if strings.Contains(path, "private-") {
			id = "private-header"
		}
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set(link.RequestIDHeader, id)
		req.Header.Set("Authorization", "Bearer test-key")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		got := w.Header().Get(link.RequestIDHeader)
		if uuid.Validate(got) != nil || (method == http.MethodPost && id != "private-header" && got != id) || (method == http.MethodGet && got == id) || strings.Contains(out.String(), "private-") {
			t.Fatalf("unsafe or missing ID: %q, %s", got, out.String())
		}
		if path == "/healthz" {
			if out.Len() != 0 {
				t.Fatal("successful probe emitted at info")
			}
			continue
		}
		var fields map[string]any
		if err := json.Unmarshal(out.Bytes(), &fields); err != nil || fields["request_id"] != got || fields["event"] != "http.request" ||
			fields["raw_path"] != nil || fields["status"] != float64(w.Code) {
			t.Fatalf("wrong log for %s: %s", path, out.String())
		}
		if method == http.MethodGet && fields["level"] != "error" ||
			method == http.MethodPost && fields["level"] != "warn" {
			t.Fatalf("wrong level: %s", out.String())
		}
		if fields["sandbox_id"] != nil || fields["cost_ms"] == nil || fields["outcome"] == nil {
			t.Fatalf("unsafe or incomplete event: %s", out.String())
		}
	}
}

func TestUntrustedCorrelation(t *testing.T) {
	for _, tc := range []struct {
		name           string
		keys           []string
		auth           string
		copies, status int
	}{
		{"rejected", []string{"pool"}, "wrong", 1, 401},
		{"disabled", nil, "", 1, 200},
		{"duplicate", []string{"pool"}, "pool", 2, 200},
		{"panic", []string{"pool"}, "pool", 0, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := zerolog.New(&buf)
			r := gin.New()
			r.Use(accessLogger(&logger), recoverLogger(), APIKeyAuth(tc.keys))
			r.GET("/test/:id", func(c *gin.Context) {
				if tc.status == 500 {
					panic("private-panic")
				}
				c.Status(200)
			})
			req := httptest.NewRequest("GET", "/test/private-path", nil)
			req.Header.Set("Authorization", "Bearer "+tc.auth)
			foreign := uuid.NewString()
			for i := 0; i < tc.copies; i++ {
				req.Header.Add(link.RequestIDHeader, foreign)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			id := rec.Header().Get(link.RequestIDHeader)
			if id == foreign || uuid.Validate(id) != nil || rec.Code != tc.status || strings.Contains(buf.String(), "private-") || strings.Contains(buf.String(), foreign) || !strings.Contains(buf.String(), id) {
				t.Fatalf("response %d, log %s", rec.Code, buf.String())
			}
		})
	}
}

func TestGatewayAccessPolicies(t *testing.T) {
	r := NewControlRouter(&Handler{}, config.Default())
	var lines []string
	for _, route := range r.Routes() {
		level := "summary"
		if route.Path == "/healthz" {
			level = "errors-only"
		}
		lines = append(lines, level+" "+route.Method+" "+route.Path)
	}
	slices.Sort(lines)
	want, err := os.ReadFile("testdata/access_policy.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != strings.Join(lines, "\n")+"\n" {
		t.Fatalf("HTTP logging policy drift in testdata/access_policy.txt, mounted routes\n%s", strings.Join(lines, "\n"))
	}
}
