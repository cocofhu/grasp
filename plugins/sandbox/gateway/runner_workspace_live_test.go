package gateway

import (
	"context"
	"crypto/rand"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// TestLiveRunnerWorkspaceResume creates one billable guest on a dedicated pool.
// Exercise file archive/restore on Docker and Kubernetes, native pause on E2B.
func TestLiveRunnerWorkspaceResume(t *testing.T) {
	driver := strings.TrimSpace(os.Getenv("GRASP_LIVE_RESUME_DRIVER"))
	if driver == "" {
		t.Skip("set GRASP_LIVE_RESUME_DRIVER for an isolated Gateway (see sandbox-gateway/GATEWAY.md)")
	}
	if os.Getenv("GRASP_LIVE_GATEWAY") == "" {
		t.Fatal("GRASP_LIVE_GATEWAY must be enabled for a dedicated test pool")
	}
	gw := liveGateway(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	info, err := gw.Capabilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Driver != driver {
		t.Fatalf("connected to %q, expected %q, refusing to allocate", info.Driver, driver)
	}

	name := NewContainerName()
	opts := liveOptions(t, name)
	opts.CreateTimeout = 8 * time.Minute
	m := NewManager(gw, opts)
	env := map[string]string{"SKIP_INNER_DOCKER": "1"}
	ApplyPasswords(env, rand.Text())
	spec := Spec{Name: name, Env: env}.ForProject()
	sb, err := m.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if err := m.DestroyByName(cleanup, sb.ID); err != nil {
			t.Errorf("destroy test sandbox %s: %v", sb.ID, err)
		}
	})
	t.Logf("created %s test sandbox %s", driver, sb.ID)
	marker := rand.Text()
	if _, err := sb.ExecScript(ctx, time.Minute, "sh", "set -Ce\nprintf %s "+marker+" > /root/workspace/.grasp-resume-probe\n"); err != nil {
		t.Fatalf("write workspace: %v", err)
	}
	kind, err := m.RecoveryKind(ctx, sb.ID)
	if err != nil {
		t.Fatal(err)
	}
	var archive *os.File
	switch kind {
	case sandboxstate.SandboxRecoveryKindFiles:
		archive = archiveAndRelease(t, ctx, m, sb, marker)
	case sandboxstate.SandboxRecoveryKindSnapshot:
		if err := m.Stop(ctx, sb.ID, 1); err != nil {
			t.Fatalf("pause: %v", err)
		}
	default:
		t.Fatalf("unexpected recovery kind %q", kind)
	}
	if status, err := m.ProbeStatus(ctx, sb.ID); err != nil || status != string(sandboxstate.SandboxObservationExited) {
		t.Fatalf("after stop: status=%q err=%v", status, err)
	}
	t.Log("confirmed stopped, starting the same allocation")
	store := opts.InjectStore.(*bundleFixture)
	if err := store.db.Model(&sandboxschema.Sandbox{}).Where("name = ?", name).Update("name", sb.ID).Error; err != nil {
		t.Fatal(err)
	}
	resumed, err := m.ResumePrepared(ctx, sb.ID, spec)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resumed.ID != sb.ID {
		t.Fatal("resume changed the allocation")
	}
	if archive != nil {
		if err := resumed.RestoreWorkspace(ctx, marker, archive); err != nil {
			t.Fatalf("restore: %v", err)
		}
	}
	got, err := resumed.Exec(ctx, time.Minute, "cat", "/root/workspace/.grasp-resume-probe")
	if err != nil || strings.TrimSpace(got) != marker {
		t.Fatalf("probe did not survive stop and resume: %v", err)
	}
	if _, err := resumed.RuntimeActivity(ctx); err != nil {
		t.Fatalf("resumed runtime: %v", err)
	}
}

// Keep the backup outside the workload. File-backed Pools destroy the PVC
// or container on stop. Check the guest's stamp before confirming release.
func archiveAndRelease(t *testing.T, ctx context.Context, m *Manager, sb *Sandbox, point string) *os.File {
	t.Helper()
	before, err := sb.WorkspaceStamp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := os.CreateTemp(t.TempDir(), "workspace-*.tgz")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = archive.Close() })
	stream, err := sb.ArchiveWorkspace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(archive, stream)
	_ = stream.Close()
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	plan, err := m.PrepareFileStop(ctx, sb.ID)
	if err != nil || !plan.Seal {
		t.Fatalf("expected live workload to seal: %v", err)
	}
	if err := sb.SetWorkspaceReadOnly(ctx, point, true); err != nil {
		t.Fatalf("seal: %v", err)
	}
	after, err := sb.WorkspaceStamp(ctx)
	if err != nil || after != before {
		t.Fatalf("workspace changed during archive: %v", err)
	}
	if err := m.ConfirmFileStop(ctx, sb.ID, 1, plan); err != nil {
		t.Fatalf("release: %v", err)
	}
	return archive
}
