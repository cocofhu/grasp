package preview

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

type removalRuntime struct {
	*registrationRuntime
	commands []string
	failed   bool
}

func (rt *removalRuntime) PrepareScript(_ context.Context, name string, _ time.Duration, interpreter, script string) (func(context.Context) (string, error), error) {
	return func(context.Context) (string, error) {
		rt.commands = append(rt.commands, name+" "+interpreter+" "+script)
		if rt.failed {
			return "", errors.New("disconnected")
		}
		return "STOPPED\n", nil
	}, nil
}

func removalService(t *testing.T) (*Service, *removalRuntime, *sandboxrecord.Resident) {
	t.Helper()
	s, rt := newRegistration(t)
	mgr := &removalRuntime{registrationRuntime: rt}
	s.mgr = mgr
	sb := &sandboxrecord.Resident{ID: 1, Name: rt.name, Status: sandboxstate.SandboxStatusRunning}
	s.opts.Allocation = func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
		return conversationapi.ChatBinding{ProjectID: "project"}, sb
	}
	return s, mgr, sb
}

func TestRemovePreviewIsolation(t *testing.T) {
	ctx := t.Context()
	s, mgr, _ := removalService(t)
	for _, id := range []string{"first", "second"} {
		if _, err := s.setPreviewPort(ctx, id, 5173, "web", "/"); err != nil {
			t.Fatal(err)
		}
	}
	first, second := activePreviewOrFail(t, s, "first"), activePreviewOrFail(t, s, "second")
	for _, id := range []uint{0, second.RegistrationID} {
		if _, err := s.RemovePreview(ctx, "first", id, true); !errors.Is(err, previewapi.ErrRegistrationGone) {
			t.Fatal("invalid registration accepted", err)
		}
	}
	if got, err := s.RemovePreview(ctx, "first", first.RegistrationID, true); err != nil || got != previewapi.PreviewShared {
		t.Fatal("shared listener", got, err)
	}
	if p, err := s.ActivePreview("first"); err != nil || p != nil {
		t.Fatal("removed preview still available", p, err)
	}
	if len(mgr.commands) != 0 || activePreviewOrFail(t, s, "second").RegistrationID != second.RegistrationID {
		t.Fatal("affected the other session")
	}
	if _, err := s.setPreviewPort(ctx, "second", 5173, "replacement", "/"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemovePreview(ctx, "second", second.RegistrationID, true); !errors.Is(err, previewapi.ErrRegistrationGone) || len(mgr.commands) != 0 {
		t.Fatal("stale card changed its replacement", err)
	}
	reg := activePreviewOrFail(t, s, "second")
	mgr.failed = true
	if _, err := s.RemovePreview(ctx, "second", reg.RegistrationID, true); !errors.Is(err, previewapi.ErrStopFailed) {
		t.Fatal("lost execution failure", err)
	}
	if activePreviewOrFail(t, s, "second").RegistrationID != reg.RegistrationID {
		t.Fatal("failed stop must preserve the registration")
	}
	mgr.failed = false
	if got, err := s.RemovePreview(ctx, "second", reg.RegistrationID, true); err != nil || got != previewapi.PreviewStopped {
		t.Fatal("retry", got, err)
	}
	if len(mgr.commands) != 2 || !strings.HasPrefix(mgr.commands[1], "sb bash set -eu\nport=5173\n") || !strings.Contains(mgr.commands[1], " 4242 ") {
		t.Fatal("unexpected listener command", mgr.commands)
	}
}

func TestRemovePreviewRevokesAssets(t *testing.T) {
	ctx := t.Context()
	s, mgr, _ := removalService(t)
	images := &testImages{}
	s.blobs = images
	a, b := seedPreview(t, s, "a"), seedPreview(t, s, "b")
	for _, id := range []uint{a, b} {
		if err := s.db.Create(&previewschema.PreviewAccessGrant{Digest: strconv.Itoa(int(id)), RegistrationID: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.RemovePreview(ctx, "a", a, false); err != nil || got != previewapi.PreviewRemoved {
		t.Fatal(got, err)
	}
	var grants []previewschema.PreviewAccessGrant
	if err := s.db.Find(&grants).Error; err != nil || len(grants) != 1 || grants[0].RegistrationID != b {
		t.Fatal(grants, err)
	}
	if images.live.Load() != 3 || s.Thumbnail(ctx, a).Version != "" || s.Thumbnail(ctx, b).Version == "" || len(mgr.commands) != 0 {
		t.Fatal("wrong preview files retired")
	}
}

func TestRemovePreviewNeverTargetsAnotherListener(t *testing.T) {
	ctx := t.Context()
	s, mgr, sb := removalService(t)
	reg := previewtypes.PreviewPort{SessionID: "chat", Port: 5173, KeepalivePID: 42, RegisteredAt: time.Now(), SandboxName: sb.Name}
	for _, edit := range []func(*previewtypes.PreviewPort){
		func(p *previewtypes.PreviewPort) { p.Port = 0; p.URL = "https://example.org" },
		func(p *previewtypes.PreviewPort) { p.KeepalivePID = 1 },
		func(p *previewtypes.PreviewPort) { p.Port = 22 },
		func(p *previewtypes.PreviewPort) { p.RegisteredAt = time.Time{} },
		func(p *previewtypes.PreviewPort) { p.SandboxName = "old" },
		func(*previewtypes.PreviewPort) { sb.Status = sandboxstate.SandboxStatusStopped },
	} {
		r := reg
		edit(&r)
		if err := s.ReplacePreview(ctx, r); err != nil {
			t.Fatal(err)
		}
		id := activePreviewOrFail(t, s, reg.SessionID).RegistrationID
		if got, err := s.RemovePreview(ctx, reg.SessionID, id, true); err != nil || got != previewapi.PreviewRemoved || len(mgr.commands) != 0 {
			t.Fatalf("unsafe stop: %+v %s %v", r, got, err)
		}
	}
}

func TestStopPreviewListenerScript(t *testing.T) {
	requireTools(t, "ss", "python3")
	port := freeTCPPort(t)
	app := exec.Command("python3", "-m", "http.server", strconv.Itoa(port), "--bind", "127.0.0.1")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Process.Kill(); _ = app.Wait() })
	waitListening(t, port)
	run := func(pid int, registered time.Time, want string) {
		t.Helper()
		script := stopListenerScript(previewtypes.PreviewPort{Port: port, KeepalivePID: pid, RegisteredAt: registered})
		out, err := exec.CommandContext(t.Context(), "bash", "-c", script).CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("expected %s: %s %v", want, out, err)
		}
	}
	now := time.Now()
	run(app.Process.Pid+1, now, "GONE")
	run(app.Process.Pid, now.Add(-time.Hour), "GONE")
	if listenerPID(t, port) != app.Process.Pid {
		t.Fatal("stale PID or registration stopped the current server")
	}
	run(app.Process.Pid, now, "STOPPED")
	run(app.Process.Pid, now, "GONE")
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal("listener did not release its port", err)
	}
	_ = ln.Close()
}
