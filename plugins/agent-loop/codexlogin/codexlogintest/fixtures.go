// Package codexlogintest provides the token endpoint and file fixtures used across Codex login tests.
package codexlogintest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/codexoauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
)

type TokenReply struct {
	Status      int
	Body        string
	NoRotation  bool
	Delay       time.Duration
	BeforeReply func()
	// Now dates issued access tokens; nil uses the wall clock. Tests that
	// shift the manager clock must shift this one too.
	Now func() time.Time
}

// TokenEndpoint is a local OAuth fixture. Each success returns a new access
// token valid for ten days and, by default, a rotated refresh token.
type TokenEndpoint struct {
	URL string

	calls atomic.Int32
	mu    sync.Mutex
	reply TokenReply
	seen  []string
}

func NewTokenEndpoint(t *testing.T) *TokenEndpoint {
	t.Helper()
	endpoint := &TokenEndpoint{}
	server := httptest.NewServer(http.HandlerFunc(endpoint.serveToken))
	t.Cleanup(server.Close)
	endpoint.URL = server.URL
	return endpoint
}

func (e *TokenEndpoint) serveToken(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/oauth/token" {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	n := int(e.calls.Add(1))
	e.mu.Lock()
	reply := e.reply
	e.seen = append(e.seen, codexoauth.TokenFingerprint(r.Form.Get("refresh_token")))
	e.mu.Unlock()
	if reply.Delay > 0 {
		time.Sleep(reply.Delay)
	}
	if reply.BeforeReply != nil {
		reply.BeforeReply()
	}
	if reply.Status != 0 {
		w.WriteHeader(reply.Status)
		_, _ = w.Write([]byte(reply.Body))
		return
	}
	now := time.Now
	if reply.Now != nil {
		now = reply.Now
	}
	out := map[string]string{
		"id_token":     credentialtest.CodexIDToken(),
		"access_token": credentialtest.CodexAccess(n, now().Add(240*time.Hour)),
	}
	if !reply.NoRotation {
		out["refresh_token"] = fmt.Sprintf("rt-%d", n)
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (e *TokenEndpoint) Set(update func(*TokenReply)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	update(&e.reply)
}

func (e *TokenEndpoint) Calls() int32 { return e.calls.Load() }

func (e *TokenEndpoint) UsedRefreshToken(index int, token string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return index >= 0 && index < len(e.seen) && e.seen[index] == codexoauth.TokenFingerprint(token)
}

type SandboxFile struct {
	mu     sync.Mutex
	body   string
	writes int
}

func NewSandboxFile(body string) *SandboxFile { return &SandboxFile{body: body} }

func (f *SandboxFile) WriteFileAtomic(_ context.Context, _ string, content []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.body, f.writes = string(content), f.writes+1
	return nil
}

func (f *SandboxFile) ReadFile(context.Context, string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []byte(f.body), nil
}

func (f *SandboxFile) Contents() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.body, f.writes
}

func AssertSandboxCopy(t *testing.T, body, wantAccess string) {
	t.Helper()
	auth, err := codexoauth.ParseAuthFile(body)
	if err != nil {
		t.Fatalf("sandbox copy: %v", err)
	}
	if auth.RefreshToken() != "" || strings.Contains(body, "rt-") {
		t.Fatal("refresh token reached a sandbox")
	}
	if wantAccess != "" && auth.AccessToken() != wantAccess {
		t.Fatal("sandbox received a different access token")
	}
}
