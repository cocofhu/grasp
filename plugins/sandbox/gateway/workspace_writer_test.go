package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestWorkspaceWriterIsPrivateUntilChecked(t *testing.T) {
	g, srv := testPool(t, "pool")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root := t.TempDir() + "/project"
	var commits atomic.Int32
	var online atomic.Bool
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case sandboxPath("guest") + "/status":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "running"})
		case sandboxPath("guest"):
			sb := GWSandbox{ID: "guest", Status: sandboxstate.SandboxGatewayRunning, Labels: map[string]string{gatewayBindingLabel: g.id},
				RuntimeBinding: "new", WorkspaceDir: root, RunnerOnline: online.Load()}
			if !sb.RunnerOnline {
				sb.WorkspaceRevision = "next"
			}
			_ = json.NewEncoder(w).Encode(sb)
		case sandboxPath("guest") + "/workspace":
			var req struct{ RuntimeBinding, WorkspaceDir, Revision, Writer string }
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.RuntimeBinding != "new" || req.WorkspaceDir != root {
				t.Error("workspace identity changed")
			}
			if req.Revision == "next" && req.Writer == "" {
				_ = json.NewEncoder(w).Encode(map[string]string{"writer": "exclusive"})
				return
			}
			if req.Revision != "" || req.Writer != "exclusive" {
				t.Error("invalid commit")
			}
			commits.Add(1)
			online.Store(true)
		default:
			http.NotFound(w, r)
		}
	})
	srv.Start()
	id := qualifiedGatewayID(g.id, "guest")
	execute := func(ctx context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "bash", "-c", command)
		cmd.Stdin = stdin
		return cmd.CombinedOutput()
	}
	m := NewManager(g, ManagerOptions{InstallationID: testInstallationID, Executor: execute})
	if status, err := m.ProbeStatus(ctx, id); err != nil || status != "pending" {
		t.Fatal("did not preserve interrupted restore", status, err)
	}
	if _, err := m.Attach(ctx, id); err == nil {
		t.Fatal("ordinary attach bypassed workspace confirmation")
	}
	sb, err := m.waitResume(ctx, id, context.Context.Err)
	if err != nil || sb.Port != 0 || sb.SSHPort == 0 || sb.WorkspaceDir != root {
		t.Fatal("missing private SSH", err)
	}
	lost := errors.New("writer expired")
	if err := sb.ConfirmWorkspace(ctx, func(context.Context) error { return lost }); !errors.Is(err, lost) || commits.Load() != 0 {
		t.Fatal("lost writer enabled traffic", err)
	}
	if err := sb.ConfirmWorkspace(ctx, context.Context.Err); err == nil || commits.Load() != 0 {
		t.Fatal("published a missing workspace root")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := sb.ConfirmWorkspace(ctx, context.Context.Err); err != nil || sb.Port == 0 || sb.restoreWriter != "" || commits.Load() != 1 {
		t.Fatal("confirmation did not switch to the checked launch", err)
	}
}
