package gateway

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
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
	other := liveRecoveryPeer(t, ctx, gw, driver)

	name := NewContainerName()
	opts := liveOptions(t, name)
	opts.CreateTimeout = 8 * time.Minute
	store := opts.InjectStore.(*bundleFixture)
	opts.DataPlanePassword = store.livePassword(name)
	m := NewManager(gw, opts)
	env := map[string]string{"SKIP_INNER_DOCKER": "1"}
	password := rand.Text()
	ApplyPasswords(env, password)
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
	store.bindLive(t, name, name, sb.ID, password)
	t.Logf("created %s test sandbox %s", driver, sb.ID)
	marker := rand.Text()
	if _, err := sb.ExecScript(ctx, time.Minute, "sh", "set -Ce\nprintf %s "+marker+" > /root/workspace/.grasp-resume-probe\ncp /root/workspace/.grasp-resume-probe /root/source/.grasp-resume-probe\n"); err != nil {
		t.Fatalf("write workspace: %v", err)
	}
	metadata := workspaceMetadata(t, ctx, sb)
	if other != nil {
		replicaCheckpoint(t, ctx, "created", sb)
		checkLiveRead(t, ctx, sb, marker)
		replicaCheckpoint(t, ctx, "taken", sb)
	}
	archive := stopLiveWorkspace(t, ctx, m, sb, marker)
	if other != nil {
		replicaCheckpoint(t, ctx, "released", sb)
		m = NewManager(other, opts)
	}
	if archive != nil {
		// A retained snapshot keeps its password. A new guest gets a fresh one.
		password = rand.Text()
		ApplyPasswords(spec.Env, password)
		store.bindLive(t, name, sb.ID, sb.ID, password)
	}
	resumed, err := m.ResumePrepared(ctx, sb.ID, spec)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resumed.ID != sb.ID {
		t.Fatal("resume changed the allocation")
	}
	if archive != nil {
		if resumed.runtimeBinding == "" || resumed.runtimeBinding == sb.runtimeBinding || !resumed.RestoringWorkspace() {
			t.Fatal("cold resume must replace the runtime and grant a temporary writer")
		}
		if err := resumed.RestoreWorkspace(ctx, marker, archive); err != nil {
			t.Fatalf("restore: %v", err)
		}
	}
	if err := resumed.ConfirmWorkspace(ctx, func(ctx context.Context) error {
		if opts.DataPlanePassword(sb.ID) != password {
			return fmt.Errorf("lost the test allocation")
		}
		return ctx.Err()
	}); err != nil || resumed.RestoringWorkspace() {
		t.Fatalf("return workspace writer: %v", err)
	}
	checkResumedWorkspace(t, ctx, resumed, metadata, marker, other != nil)
}

func liveRecoveryPeer(t *testing.T, ctx context.Context, gw *GatewayClient, driver string) *GatewayClient {
	t.Helper()
	info, err := gw.Capabilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	peer := os.Getenv("GRASP_LIVE_K8S_PEER")
	if peer != "" && (driver != string(DriverKubernetes) || os.Getenv("TEST_POSTGRES_DSN") == "" || peer == os.Getenv("GRASP_LIVE_GATEWAY")) {
		t.Fatal("replica exercise requires distinct Kubernetes endpoints and an isolated PostgreSQL fixture")
	}
	if info.Driver != driver {
		t.Fatalf("connected to %q, expected %q, refusing to allocate", info.Driver, driver)
	}

	var other *GatewayClient
	if peer != "" {
		other = liveGatewayAt(t, peer)
		caps, err := other.Capabilities(ctx)
		if err != nil || caps.Driver != driver || caps.DefaultImage != info.DefaultImage ||
			!caps.Capabilities.GuardedFileStop || !info.Capabilities.GuardedFileStop {
			t.Fatalf("incompatible Kubernetes peer: %v", err)
		}
	}
	return other
}

func stopLiveWorkspace(t *testing.T, ctx context.Context, m *Manager, sb *Sandbox, marker string) *os.File {
	t.Helper()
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
	return archive
}

func checkResumedWorkspace(t *testing.T, ctx context.Context, resumed *Sandbox, metadata, marker string, replicas bool) {
	t.Helper()
	if workspaceMetadata(t, ctx, resumed) != metadata {
		t.Fatal("workspace permissions or ownership changed")
	}
	for _, dir := range []string{"/root/workspace", "/root/source"} {
		got, err := resumed.Exec(ctx, time.Minute, "cat", dir+"/.grasp-resume-probe")
		if err != nil || strings.TrimSpace(got) != marker {
			t.Fatalf("probe in %s did not survive stop and resume: %v", dir, err)
		}
	}
	if _, err := resumed.ExecScript(ctx, time.Minute, "sh", "set -Ce\nprintf %s ok > /root/workspace/.grasp-after-resume\nprintf %s ok > /root/source/.grasp-after-resume\n"); err != nil {
		t.Fatalf("normal writer after confirmation: %v", err)
	}
	if replicas {
		replicaCheckpoint(t, ctx, "restored", resumed)
		checkLiveRead(t, ctx, resumed, marker)
		replicaCheckpoint(t, ctx, "online", resumed)
	}
	if _, err := resumed.RuntimeActivity(ctx); err != nil {
		t.Fatalf("resumed runtime: %v", err)
	}
}

// Keep the backup outside the workload. File-backed Pools destroy the PVC
// or container on stop. Check the guest's stamp before confirming release.
func archiveAndRelease(t *testing.T, ctx context.Context, m *Manager, sb *Sandbox, point string) *os.File {
	t.Helper()
	checkLiveIdle(t, ctx, sb)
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
	checkLiveIdle(t, ctx, sb)
	after, err := sb.WorkspaceStamp(ctx)
	if err != nil || after != before {
		t.Fatalf("workspace changed during archive: %v", err)
	}
	if err := m.ConfirmFileStop(ctx, sb.ID, 1, plan); err != nil {
		t.Fatalf("release: %v", err)
	}
	return archive
}
