package router

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	execapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
)

// Only the business decision is stubbed. Use the real registered route,
// handler, response writer and middleware. Do not emit log events in the stub.
type ciConflictDecision struct {
	*session.Service
	count int
}

func (s *ciConflictDecision) Create(_ context.Context, _ string, _ execapi.CreateInput) (*session.ConversationView, error) {
	s.count++
	return nil, apperr.New(http.StatusConflict, apperr.RequestConflict, "snapshot unavailable", nil)
}

// Use the mounted endpoint and a controlled rejection. Keep this test serial
// because it temporarily captures the process logger.
func TestCIConflictHTTPLog(t *testing.T) {
	prev, mode := log.Logger, gin.Mode()
	t.Cleanup(func() { log.Logger = prev; gin.SetMode(mode) })
	gin.SetMode(gin.TestMode)
	var sink bytes.Buffer
	log.Logger = zerolog.New(&sink).Level(zerolog.InfoLevel)
	svc := &ciConflictDecision{}
	handler := RouteInputs{}.Router(&handlers.Handlers{Conversation: svc}, nil)
	const path = "/api/conversations"
	const marker = "CI_PRIVATE_MARKER"
	seen := map[string]bool{}
	for i := 1; i <= 2; i++ {
		sink.Reset()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path+"?demo="+marker, strings.NewReader("{\"title\":\""+marker+"\"}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://client.example")
		handler.ServeHTTP(rec, req)

		// Independent expectations come from the test inputs and the HTTP result.
		var reply apperr.Response
		if svc.count != i || rec.Code != http.StatusConflict || json.Unmarshal(rec.Body.Bytes(), &reply) != nil || reply.Code != apperr.RequestConflict {
			t.Fatalf("unexpected business result on attempt %d (HTTP %d, Create count %d)", i, rec.Code, svc.count)
		}
		if rec.Header().Get("Access-Control-Expose-Headers") != "X-Request-ID" {
			t.Fatal("browser cannot read the request ID on the API response")
		}
		id := rec.Header().Get("X-Request-ID")
		if id == "" || seen[id] {
			t.Errorf("attempt %d: missing or reused response request ID", i)
		}
		seen[id] = true
		if strings.Contains(sink.String(), marker) {
			t.Errorf("attempt %d: application data appeared in logs", i)
		}
		event := singleRequestEvent(t, sink.Bytes())
		if event["request_id"] != id {
			t.Errorf("attempt %d: log and response request IDs differ", i)
		}
		if event["path"] != path || event["method"] != http.MethodPost || event["status"] != float64(rec.Code) || event["error_code"] != string(reply.Code) || event["outcome"] != "rejected" {
			t.Errorf("attempt %d: incorrect or incomplete rejection event", i)
		}
	}
}

func singleRequestEvent(t *testing.T, output []byte) map[string]any {
	t.Helper()
	var request map[string]any
	for line := range bytes.SplitSeq(bytes.TrimSpace(output), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal("invalid structured log")
		}
		if event["event"] != "http.request" {
			continue
		}
		if request != nil {
			t.Fatal("duplicate http.request event")
		}
		request = event
	}
	if request == nil {
		t.Fatal("missing http.request event")
	}
	return request
}

type previewProbe struct{ previewapi.Access }

func (*previewProbe) MatchHost(context.Context, string) (string, bool) { return "", true }

func TestPreviewAccessLog(t *testing.T) {
	prev, mode := log.Logger, gin.Mode()
	t.Cleanup(func() { log.Logger = prev; gin.SetMode(mode) })
	gin.SetMode(gin.TestMode)
	var sink bytes.Buffer
	log.Logger = zerolog.New(&sink)
	handler := RouteInputs{}.Router(&handlers.Handlers{Preview: &previewProbe{}}, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://private-host.example/private-route?key=private-token", nil)
	handler.ServeHTTP(rec, req)
	var event map[string]any
	if rec.Code != http.StatusNotFound || json.Unmarshal(sink.Bytes(), &event) != nil || strings.Contains(sink.String(), "private-") ||
		event["event"] != "http.request" || event["request_id"] != rec.Header().Get("X-Request-ID") || event["status"] != float64(404) {
		t.Fatalf("untracked or unsafe preview failure %v", event)
	}
}
