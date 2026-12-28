package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func TestWorkspaceWriterIsPrivateUntilChecked(t *testing.T) {
	g, srv := testPool(t, "pool")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	home := t.TempDir()
	root := home + "/project"
	var commits atomic.Int32
	var online atomic.Bool
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case sandboxPath("guest") + link.StreamSuffix:
			serveWriterSSH(t, w, r)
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
	execute := func(ctx context.Context, command string, stdin io.Reader) ([]byte, error) {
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
	if err != nil || sb.Port != 0 || sb.creds().open == nil || !sb.RestoringWorkspace() || sb.WorkspaceDir != root {
		t.Fatal("missing private SSH", err)
	}
	checkInteractiveDialers(t, sb, false)
	private := sb.creds()
	if private.host.binding != "new" {
		t.Fatal("host key no longer scoped to the launch")
	}
	before := openWriterSSH(t, private, "exclusive")
	lost := errors.New("writer expired")
	if err := sb.ConfirmWorkspace(ctx, func(context.Context) error { return lost }); !errors.Is(err, lost) || commits.Load() != 0 {
		t.Fatal("lost writer enabled traffic", err)
	}
	prepareWriterRoots(t, ctx, sb, home, &commits)
	if err := sb.ConfirmWorkspace(ctx, context.Context.Err); err != nil || sb.Port == 0 || sb.restoreWriter != nil || commits.Load() != 1 {
		t.Fatal("confirmation did not switch to the checked launch", err)
	}
	checkInteractiveDialers(t, sb, true)
	expectWriterClosed(t, before, private)
	openWriterSSH(t, sb.creds(), "new")
}

func prepareWriterRoots(t *testing.T, ctx context.Context, sb *Sandbox, home string, commits *atomic.Int32) {
	t.Helper()
	for _, dir := range []string{"/project", "/source"} {
		if err := sb.ConfirmWorkspace(ctx, context.Context.Err); err == nil || commits.Load() != 0 {
			t.Fatalf("published without %s", dir)
		}
		if err := os.Mkdir(home+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func checkInteractiveDialers(t *testing.T, sb *Sandbox, ready bool) {
	t.Helper()
	if (sb.IDE != nil) != ready || (sb.sshCredentials(link.Terminal).open != nil) != ready {
		t.Fatalf("interactive dialers did not follow workspace confirmation, ready=%v", ready)
	}
}

func serveWriterSSH(t *testing.T, w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(link.BindingHeader)
	link.ServeStream(t.Context(), w, r, key, func(req link.OpenRequest) (net.Conn, error) {
		if req.Target != (link.Target{Service: link.SSH}) {
			return nil, link.ErrService
		}
		local, peer := net.Pipe()
		go func() {
			defer func() { _ = peer.Close() }()
			_, _ = io.WriteString(peer, key+"\n")
			_, _ = io.Copy(io.Discard, peer)
		}()
		return local, nil
	})
}

func openWriterSSH(t *testing.T, creds sshCreds, want string) net.Conn {
	t.Helper()
	c, err := creds.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	got, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || got != want+"\n" {
		t.Fatal("wrong SSH binding", err)
	}
	return c
}

func expectWriterClosed(t *testing.T, c net.Conn, retired sshCreds) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var b [1]byte
	if _, err := c.Read(b[:]); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("retired SSH stream remains open", err)
	}
	if stale, err := retired.open(t.Context()); err == nil {
		_ = stale.Close()
		t.Fatal("retired binding opened another SSH stream")
	}
}

func TestPrivateSSHRetirement(t *testing.T) {
	for _, reason := range []string{"lease", "launch"} {
		t.Run(reason, func(t *testing.T) {
			g, control := testPool(t, "pool")
			control.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				serveWriterSSH(t, w, r)
			})
			control.Start()
			g.bridge.observe(g.bridge.begin(), "guest", "first")
			life, revoke := context.WithCancel(t.Context())
			defer revoke()
			s := &Sandbox{ID: qualifiedGatewayID("pool", "guest"), mgr: NewManager(g, ManagerOptions{InstallationID: testInstallationID}),
				runtimeBinding: "first", restoreWriter: &workspaceWriter{token: "writer", life: life, revoke: revoke}}
			creds := s.creds()
			conn := openWriterSSH(t, creds, "writer")
			if reason == "lease" {
				revoke()
			} else {
				g.bridge.observe(g.bridge.begin(), "guest", "replacement")
			}
			expectWriterClosed(t, conn, creds)
		})
	}
}
