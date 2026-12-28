package routes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

type doctorStore struct {
	attachments.Service
	finish  chan struct{}
	owner   string
	present bool
	deletes int
}

func (s *doctorStore) SaveFile(_ context.Context, sessionID, _ string, _ io.Reader) (attachments.Artifact, error) {
	s.owner = sessionID
	s.present = true
	return attachments.Artifact{ID: "probe"}, nil
}

func (s *doctorStore) ArtifactSession(_ context.Context, id string) (string, bool, error) {
	return s.owner, s.present && id == "probe", nil
}

func (s *doctorStore) CanGetArtifact(context.Context, string, attachments.FileRef, bool) error {
	<-s.finish
	return attachments.ErrNotFound
}

func (s *doctorStore) DeleteForSessions(context.Context, ...string) error {
	s.deletes++
	if s.deletes == 1 {
		// Storage errors must not be confused with an unknown session.
		return os.ErrNotExist
	}
	s.present = false
	return nil
}

func startDoctor(t *testing.T, host *mcp.Host, store *doctorStore) (map[string]string, func(string) int) {
	t.Helper()
	tools := host.ToolInputs()
	toolregtest.SetArtifacts(&tools, store, nil)
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	in := Inputs{MCP: host, Service: store}
	h := in.doctorHandler(func(*gin.Context) bool { return true },
		func(c *gin.Context, err error) { c.AbortWithStatus(err.(*apperr.Error).Status) })
	r := gin.New()
	r.POST("/", h)
	r.DELETE("/:id", h)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	var s map[string]string
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatal(w.Code)
	}
	return s, func(token string) int {
		req := httptest.NewRequest(http.MethodDelete, "/"+s["id"], nil)
		req.Header.Set("X-Grasp-Doctor-Cleanup", token)
		result := httptest.NewRecorder()
		r.ServeHTTP(result, req)
		return result.Code
	}
}

func TestDoctorCleanupWaitsForReadAndRetries(t *testing.T) {
	plugintest.Requires(t, "artifact")
	synctest.Test(t, func(t *testing.T) {
		host := mcp.NewTransport()
		defer host.Stop()
		store := &doctorStore{finish: make(chan struct{})}
		s, remove := startDoctor(t, host, store)
		sid, token := s["session_a"], s["token_a"]
		const read = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"probe","revision":1}}}`
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(read))
		go host.ServeSessionHTTP(httptest.NewRecorder(), req, sid, token)
		synctest.Wait()
		status := make(chan int, 1)
		go func() { status <- remove(s["cleanup_token"]) }()
		synctest.Wait()
		if host.AuthorizeSession(sid, token) || store.deletes > 0 {
			t.Error("cleanup must revoke immediately and wait for the accepted read")
		}
		close(store.finish)
		synctest.Wait()
		if got := <-status; got != http.StatusServiceUnavailable || !store.present || store.deletes != 1 {
			t.Fatalf("cleanup = %d, present=%t, attempts=%d", got, store.present, store.deletes)
		}
		if host.AuthorizeSession(sid, token) || remove("wrong") != http.StatusNotFound {
			t.Fatal("failed cleanup restored access")
		}
		if remove(s["cleanup_token"]) != http.StatusNoContent || store.present || store.deletes != 2 {
			t.Fatal("cleanup could not be retried")
		}
	})
}

func TestDoctorExpiryRetriesFailedDelete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		host := mcp.NewTransport()
		defer host.Stop()
		store := &doctorStore{present: true}
		s, _ := startDoctor(t, host, store)
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if store.deletes != 1 || host.AuthorizeSession(s["session_a"], s["token_a"]) {
			t.Fatal("expired credentials survived a storage failure")
		}
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if store.deletes != 2 || store.present {
			t.Fatal("expiry failed to retry cleanup")
		}
	})
}
