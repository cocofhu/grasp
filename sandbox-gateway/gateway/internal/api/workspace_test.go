package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/driver/fake"
	"sandbox-gateway/internal/service"

	"github.com/cocofhu/grasp/link"
)

func (p *runnerPool) workspaceRevision(t *testing.T) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/sandboxes/"+p.agent.Instance, nil)
		req.Header.Set("Authorization", "Bearer "+testPoolKey)
		w := httptest.NewRecorder()
		p.a.Config.Handler.ServeHTTP(w, req)
		var row sandboxDTO
		if json.Unmarshal(w.Body.Bytes(), &row) != nil || row.RunnerOnline || row.RuntimeBinding != p.agent.Binding() {
			t.Fatal("unexpected project status", w.Code)
		}
		if row.WorkspaceRevision != "" {
			return row.WorkspaceRevision
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no private Runner")
	return ""
}

func (p *runnerPool) workspaceStream(t *testing.T, token string, kind link.Service, allow bool) {
	t.Helper()
	endpoint := p.a.URL + "/api/v1/sandboxes/" + p.agent.Instance + link.StreamSuffix
	conn, err := link.DialService(t.Context(), p.a.Client().Transport.(*http.Transport), endpoint, testPoolKey, token, link.Target{Service: kind})
	if conn != nil {
		defer func() { _ = conn.Close() }()
	}
	if !allow {
		if !errors.Is(err, link.ErrOffline) {
			t.Fatal("expected closed workspace", kind, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var response [1]byte
	if _, err := conn.Read(response[:]); err != nil || response[0] != link.ActivityIdle {
		t.Fatal("workspace stream did not reach Runner", err)
	}
}

func TestProjectColdStartRequiresWriterConfirmation(t *testing.T) {
	const root = "/saved/project"
	provider := fake.New()
	p := newRunnerPoolFor(t, provider, service.CreateRequest{Env: map[string]string{"GRASP_PROJECT_RUNTIME": "1"}, WorkspaceDir: root})
	p.connect(t, p.a)
	old := p.agent.Binding()
	p.coldStart(t)
	p.register(t, p.b)
	ctx, id, launch := t.Context(), p.agent.Instance, p.agent.Binding()
	control := func(n *replica, binding, dir, revision, writer string, want int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"runtimeBinding": binding, "workspaceDir": dir, "revision": revision, "writer": writer})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/sandboxes/"+id+"/workspace", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+testPoolKey)
		w := httptest.NewRecorder()
		n.Config.Handler.ServeHTTP(w, r)
		var result struct{ Writer string }
		if w.Code != want || (want == http.StatusOK && json.Unmarshal(w.Body.Bytes(), &result) != nil) {
			t.Fatalf("workspace response %d, want %d", w.Code, want)
		}
		return result.Writer
	}
	revision := p.workspaceRevision(t)
	p.workspaceStream(t, old, link.SSH, false)
	p.workspaceStream(t, launch, link.Session, false)
	first := control(p.a, launch, root, revision, "", http.StatusOK)
	control(p.c, launch, root, revision, "", http.StatusConflict)
	p.workspaceStream(t, first, link.SSH, true)
	p.workspaceStream(t, first, link.Session, false)
	for _, kind := range []link.Service{link.IDE, link.Terminal} {
		p.workspaceStream(t, launch, kind, false)
		p.workspaceStream(t, first, kind, false)
	}
	second := control(p.c, launch, root, p.workspaceRevision(t), "", http.StatusOK)
	p.workspaceStream(t, first, link.SSH, false)
	p.workspaceStream(t, second, link.SSH, true)
	control(p.a, launch, root, "", first, http.StatusConflict)
	control(p.a, old, root, "", second, http.StatusConflict)
	control(p.a, launch, "/other", "", second, http.StatusConflict)
	if err := provider.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	control(p.b, launch, root, "", second, http.StatusConflict)
	if err := provider.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	control(p.b, launch, root, "", second, http.StatusOK)
	control(p.a, launch, root, "", second, http.StatusConflict)
	p.workspaceStream(t, second, link.SSH, false)
	p.workspaceStream(t, launch, link.Session, true)
	for _, kind := range []link.Service{link.IDE, link.Terminal} {
		p.workspaceStream(t, old, kind, false)
		p.workspaceStream(t, second, kind, false)
		p.workspaceStream(t, launch, kind, true)
	}
	p.online(t, true)
	if err := p.a.svc.Stop(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if err := p.c.svc.StartPrepared(ctx, id, driver.StartOptions{RuntimeBinding: old}); err == nil {
		t.Fatal("accepted stale cold start after another release")
	}
}

// A forwards a private stream to B. C changes the writer without changing
// either the launch or its WSS connection.
func TestWorkspaceRetiresOpenWriter(t *testing.T) {
	const root = "/saved/project"
	p := newRunnerPoolFor(t, fake.New(), service.CreateRequest{Env: map[string]string{"GRASP_PROJECT_RUNTIME": "1"}, WorkspaceDir: root})
	p.coldStart(t)
	p.writerInput = make(chan []byte, 1)
	p.register(t, p.b)
	ctx, id, launch := t.Context(), p.agent.Instance, p.agent.Binding()
	claim := func() string {
		t.Helper()
		writer, err := p.c.svc.WorkspaceRestore(ctx, id, launch, root, p.workspaceRevision(t), "")
		if err != nil || writer == "" {
			t.Fatal("claim failed", err)
		}
		row, err := p.a.svc.Get(id)
		if err != nil || strings.Contains(row.SpecJSON, writer) || strings.Contains(row.EnvJSON, writer) {
			t.Fatal("workspace writer must not be persisted", err)
		}
		p.workspaceStream(t, p.workspaceRevision(t), link.SSH, false)
		return writer
	}
	writer := claim()
	for _, confirm := range []bool{false, true} {
		endpoint := p.a.URL + "/api/v1/sandboxes/" + id + link.StreamSuffix
		conn, err := link.DialService(ctx, p.a.Client().Transport.(*http.Transport), endpoint, testPoolKey, writer, link.Target{Service: link.SSH})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Write([]byte("a")); err != nil {
			t.Fatal(err)
		}
		var ack [1]byte
		if _, err := io.ReadFull(conn, ack[:]); err != nil || ack[0] != 'a' {
			t.Fatal("first segment not delivered", err)
		}
		if confirm {
			if _, err := p.c.svc.WorkspaceRestore(ctx, id, launch, root, "", writer); err != nil {
				t.Fatal(err)
			}
		} else {
			writer = claim()
		}
		_, _ = conn.Write([]byte("b"))
		select {
		case payload := <-p.writerInput:
			if string(payload) != "a" {
				t.Errorf("retired writer reached Runner after confirmation=%v: %q", confirm, payload)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("retired stream did not close")
		}
	}
}
