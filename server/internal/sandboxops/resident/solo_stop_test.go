package resident

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/solobackup"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"gorm.io/gorm"
)

// workspaceExec stands in for tar inside the guest.
type workspaceExec struct {
	mu        sync.Mutex
	archive   string
	failTar   bool
	restored  []string
	archives  int
	failUntar bool
	guestBusy bool
	trims     []string
}

func (w *workspaceExec) install(t *testing.T) {
	t.Helper()
	t.Cleanup(sandbox.SetExecHook(func(_ context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		switch {
		case strings.Contains(command, "'python3' '-'"):
			if w.guestBusy {
				return []byte(`{"busy":true}`), nil
			}
			return []byte(`{"busy":false}`), nil
		case strings.Contains(command, "'sh' '-s' '--'"):
			w.trims = append(w.trims, command)
			return []byte(`{"cachedKiB":4194304,"freedKiB":3145728}`), nil
		case strings.Contains(command, "-czf"):
			w.archives++
			if !strings.Contains(command, "--exclude=node_modules") {
				return nil, errors.New("dependency directories were archived")
			}
			if w.failTar {
				return nil, errors.New("tar: read error")
			}
			return []byte(w.archive), nil
		case strings.Contains(command, "-xzf"):
			b, _ := io.ReadAll(stdin)
			if w.failUntar {
				return []byte("tar: corrupt archive"), errors.New("exit 2")
			}
			w.restored = append(w.restored, string(b))
		}
		return nil, nil
	}))
}

func (w *workspaceExec) restoredArchives() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.restored...)
}

type stopFixture struct {
	solo  *solosession.SoloService
	sbx   *SandboxService
	fg    *sandboxtest.FakeGateway
	db    *gorm.DB
	exec  *workspaceExec
	store solobackup.Store
	id    string
}

func newStopFixture(t *testing.T) *stopFixture {
	t.Helper()
	bound := make(chan struct{})
	acp, port := fakeACPServerWithConnectGate(t, bound)
	t.Cleanup(acp.Close)
	solo, sbx, fg, db := newSoloFixture(t, port, 3)
	insertSoloModelConfig(t, db)
	store, err := solobackup.NewLocal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	solo.SetBackupStore(store)
	solo.SetChatterForTest(newRestoreChat(false))
	exec := &workspaceExec{archive: "workspace-archive-v1"}
	exec.install(t)
	view, err := solo.Create(context.Background(), "alice", solosession.SoloCreateInput{AgentName: "agentA"})
	// Create saves the sandbox ID that the ready callback uses to find the session.
	close(bound)
	if err != nil {
		t.Fatal(err)
	}
	f := &stopFixture{solo: solo, sbx: sbx, fg: fg, db: db, exec: exec, store: store, id: view.ID}
	f.waitStatus(t, models.SoloStatusRunning)
	return f
}

func (f *stopFixture) row(t *testing.T) models.SoloSession {
	t.Helper()
	var row models.SoloSession
	if err := f.db.First(&row, "id = ?", f.id).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *stopFixture) waitStatus(t *testing.T, status models.SoloStatus) models.SoloSession {
	t.Helper()
	waitFor(t, "session "+string(status), func() bool { return f.row(t).Status == status })
	return f.row(t)
}

func (f *stopFixture) stop(t *testing.T) models.SoloSession {
	t.Helper()
	stopMessages := func() int {
		var messages []models.SoloMessage
		if err := f.db.Where("session_id = ? AND role = ?", f.id, "system").Find(&messages).Error; err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, msg := range messages {
			if msg.Content == "环境已停止，恢复点已保存" || strings.HasPrefix(msg.Content, "停止未完成，可重试：") {
				count++
			}
		}
		return count
	}
	previous := stopMessages()
	if _, err := f.solo.Stop(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	f.waitStatus(t, models.SoloStatusStopped)
	// Reclaim marks the session stopped before finishStop's final update and
	// notification. Wait for that update to finish before tests mutate GORM's
	// callback registry or start another recovery operation.
	waitFor(t, "stop confirmation", func() bool { return stopMessages() > previous })
	return f.row(t)
}

func wantSoloCode(t *testing.T, err error, code apperr.Code) {
	t.Helper()
	var se *SoloError
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func (f *stopFixture) recovery(t *testing.T) *models.Sandbox {
	t.Helper()
	row, err := f.sbx.Get(f.row(t).SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	return (*models.Sandbox)(row)
}

func TestSoloStopSavesBeforeReleaseAndRestoresLatest(t *testing.T) {
	f := newStopFixture(t)
	f.db.Create(&models.SoloMessage{ID: "m1", SessionID: f.id, Role: "user", Content: "hi"})
	f.stop(t)
	first := f.recovery(t)
	if first.Status != "stopped" || first.RecoveryKind != "files" || len(first.RecoveryPoints) != 1 {
		t.Fatalf("recovery = %+v", first)
	}
	oldKey := first.RecoveryPoints[0].Key
	if _, err := f.solo.Resume(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	f.waitStatus(t, models.SoloStatusRunning)
	if got := f.exec.restoredArchives(); len(got) != 1 || got[0] != "workspace-archive-v1" {
		t.Fatalf("restored = %q", got)
	}
	if !f.row(t).ResumeContextPending {
		t.Fatal("cold restore must replay conversation context")
	}
	f.exec.mu.Lock()
	f.exec.archive = "workspace-archive-v2"
	f.exec.mu.Unlock()
	f.stop(t)
	latest := f.recovery(t)
	if len(latest.RecoveryPoints) != 1 || latest.RecoveryPoints[0].Key == oldKey {
		t.Fatalf("retention = %+v", latest.RecoveryPoints)
	}
	if rc, err := f.store.Open(context.Background(), oldKey); err == nil {
		_ = rc.Close()
		t.Fatal("old stored object was not physically deleted")
	}
	if _, err := f.solo.Close(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sbx.Get(latest.ID); err == nil {
		t.Fatal("cancel kept sandbox row")
	}
	if rc, err := f.store.Open(context.Background(), latest.RecoveryPoints[0].Key); err == nil {
		_ = rc.Close()
		t.Fatal("cancel kept backup object")
	}
}

func TestE2BStopUsesSnapshotWithoutFileStorage(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	f.solo.SetBackupStore(nil)
	f.stop(t)
	row := f.recovery(t)
	if row.RecoveryKind != "snapshot" || len(row.RecoveryPoints) != 0 {
		t.Fatalf("snapshot recovery = %+v", row)
	}
	f.exec.mu.Lock()
	count := f.exec.archives
	f.exec.mu.Unlock()
	if count != 0 {
		t.Fatal("E2B duplicated its snapshot with a file archive")
	}
	if _, err := f.solo.Resume(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	if f.waitStatus(t, models.SoloStatusRunning).ResumeContextPending {
		t.Fatal("warm restore replayed conversation")
	}
}

func TestSoloFailedSaveDoesNotReleaseSandbox(t *testing.T) {
	f := newStopFixture(t)
	f.exec.mu.Lock()
	f.exec.failTar = true
	f.exec.mu.Unlock()
	if _, err := f.solo.Stop(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "save failure", func() bool { r := f.row(t); return r.Status == models.SoloStatusRunning && r.Error != "" })
	if row := f.recovery(t); row.Status != "running" || len(row.RecoveryPoints) != 1 || !row.RecoveryPoints[0].Deleting {
		t.Fatalf("failed save released data: %+v", row)
	}
	if status, _ := f.sbx.mgr.ProbeStatus(context.Background(), f.recovery(t).Name); status != "running" {
		t.Fatal("provider stopped after save failure")
	}
}

func TestSoloRestoreCorruptionKeepsRecoveryAndDoesNotStart(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	row := f.recovery(t)
	row.RecoveryPoints[0].SHA256 = strings.Repeat("0", 64)
	if err := f.db.Model(row).Select("recovery_points").Updates(row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.solo.Resume(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "checksum failure", func() bool {
		r := f.row(t)
		return r.Status == models.SoloStatusStopped && strings.Contains(r.Error, "checksum")
	})
	if status, _ := f.sbx.mgr.ProbeStatus(context.Background(), row.Name); status != "exited" {
		t.Fatalf("corrupt archive started a workload: %s", status)
	}
	if len(f.recovery(t).RecoveryPoints) != 1 {
		t.Fatal("failed restore deleted recovery point")
	}
}

func TestSoloFailedRestoreRetainsCapacityAndRecovery(t *testing.T) {
	f := newStopFixture(t)
	f.stop(t)
	f.exec.mu.Lock()
	f.exec.failUntar = true
	f.exec.mu.Unlock()
	if _, err := f.solo.Resume(context.Background(), f.id, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "extract failure", func() bool {
		r := f.row(t)
		return r.Status == models.SoloStatusStopped && strings.Contains(r.Error, "corrupt archive")
	})
	row := f.recovery(t)
	if row.Status != "error" || len(row.RecoveryPoints) != 1 {
		t.Fatalf("partial restore did not remain allocated: %+v", row)
	}
	cap, err := f.sbx.Capacity()
	if err != nil || cap.Used != 1 {
		t.Fatalf("capacity = %+v %v", cap, err)
	}
}

func TestSandboxUnifiedRetentionKeepsSuccessfulPoints(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.SetBackupKeep(2)
	keys := []string{}
	for i := 0; i < 3; i++ {
		f.stop(t)
		keys = append(keys, f.recovery(t).RecoveryPoints[0].Key)
		if i < 2 {
			if _, err := f.solo.Resume(context.Background(), f.id, "alice"); err != nil {
				t.Fatal(err)
			}
			f.waitStatus(t, models.SoloStatusRunning)
		}
	}
	row := f.recovery(t)
	if len(row.RecoveryPoints) != 2 || row.RecoveryPoints[0].Key != keys[2] || row.RecoveryPoints[1].Key != keys[1] {
		t.Fatalf("retention = %+v", row.RecoveryPoints)
	}
	if rc, err := f.store.Open(context.Background(), keys[0]); err == nil {
		_ = rc.Close()
		t.Fatal("oldest archive remains")
	}
}

func TestSoloManualStopProtectsQueuedTurn(t *testing.T) {
	f := newStopFixture(t)
	busy := newRestoreChat(true)
	f.solo.SetChatterForTest(busy)
	if _, err := f.solo.SendWithReferences(f.id, "alice", "work", nil, nil); err != nil {
		t.Fatal(err)
	}
	<-busy.Started
	if _, err := f.solo.SendWithReferences(f.id, "alice", "next", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.solo.Stop(context.Background(), f.id, "alice"); err == nil {
		t.Fatal("active work was stopped")
	} else {
		wantSoloCode(t, err, "session_busy")
	}
	close(busy.Release)
}

func TestUnifiedIdleReclaimCoversEveryPurpose(t *testing.T) {
	for _, purpose := range []string{"solo", "run"} {
		t.Run(purpose, func(t *testing.T) {
			f := newStopFixture(t)
			f.fg.Driver = "e2b"
			row := f.recovery(t)
			f.db.Model(&models.Sandbox{}).Where("id = ?", row.ID).Update("purpose", purpose)
			expireModelIdle(t, f.sbx, row.ID)
			f.sbx.sweepOnce(context.Background())
			if got, _ := f.sbx.Get(row.ID); got.Status != "stopped" || got.RecoveryKind != "snapshot" {
				t.Fatalf("idle %s not saved: %+v", purpose, got)
			}
		})
	}
}

func TestContainerSandboxesAreNeverIdleReclaimed(t *testing.T) {
	for _, driver := range []string{"docker", "kubernetes"} {
		for _, purpose := range []string{"solo", "run"} {
			t.Run(driver+"/"+purpose, func(t *testing.T) {
				f := newStopFixture(t)
				f.fg.Driver = sandbox.Driver(driver)
				row := f.recovery(t)
				f.db.Model(&models.Sandbox{}).Where("id = ?", row.ID).Update("purpose", purpose)
				expireModelIdle(t, f.sbx, row.ID)
				f.sbx.sweepOnce(context.Background())
				got := f.recovery(t)
				if got.Status != "running" || len(got.RecoveryPoints) != 0 || len(f.exec.restoredArchives()) != 0 {
					t.Fatalf("idle %s %s was reclaimed: %+v", driver, purpose, got)
				}
				if f.sbx.view(context.Background(), residentRecord(got)).DestroyAt != nil {
					t.Fatal("container sandbox must not show a reclaim deadline")
				}
				if err := f.sbx.reclaimLocked(context.Background(), row.ID, true); err == nil {
					t.Fatal("automatic reclaim released a container sandbox")
				}
				if err := f.sbx.Reclaim(context.Background(), row.ID); err != nil {
					t.Fatal(err)
				}
				if got := f.recovery(t); got.Status != "stopped" || len(got.RecoveryPoints) != 1 {
					t.Fatalf("manual stop must still save and release: %+v", got)
				}
			})
		}
	}
}
