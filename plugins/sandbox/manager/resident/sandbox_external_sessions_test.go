package resident

import (
	"context"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// AcquireExternalSession marks a user connection (for example a local IDE
// over the SSH gateway) that is using sandbox id. While any is open the
// sandbox is not idle-reclaimed or memory-trimmed. When the last one closes,
// the idle interval restarts from that moment. The returned release is safe
// to call more than once. A failed registration returns nil.
func (s *Service) AcquireExternalSession(id uint) (release func()) {
	release, err := s.acquireExternalSession(context.Background(), id)
	if err != nil {
		return nil
	}
	return release
}

func (s *Service) acquireExternalSession(ctx context.Context, id uint) (func(), error) {
	var records externalLeases
	if s != nil && s.db != nil {
		records = sandboxrecords.NewRecords(s.db)
	}
	return s.holdExternalSession(ctx, id, records, nil, workspaceLease)
}

func TestExternalSessionCountAndIdempotentRelease(t *testing.T) {
	s := &SandboxService{}
	if s.ExternalSessions(1) != 0 {
		t.Fatal("fresh service reports a session")
	}
	a := s.AcquireExternalSession(1)
	b := s.AcquireExternalSession(1)
	if got := s.ExternalSessions(1); got != 2 {
		t.Fatalf("sessions = %d, want 2", got)
	}
	a()
	a()
	if got := s.ExternalSessions(1); got != 1 {
		t.Fatalf("double release dropped another session: %d", got)
	}
	if _, ended := s.externalEnded[1]; ended {
		t.Fatal("idle interval restarted while a session is still open")
	}
	b()
	if s.ExternalSessions(1) != 0 || s.externalBusy(1) {
		t.Fatal("last release left the sandbox busy")
	}
	if s.externalEnded[1].IsZero() {
		t.Fatal("last release must record when the idle interval restarts")
	}
	var nilSvc *SandboxService
	nilSvc.AcquireExternalSession(1)()
	s.AcquireExternalSession(0)()
	if nilSvc.ExternalSessions(1) != 0 || s.ExternalSessions(0) != 0 {
		t.Fatal("nil service or zero id must be a no-op")
	}
}

func TestExternalSessionBlocksIdleReclaimAndTrim(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	f.sbx.memoryTrim = MemoryTrimPolicy{IdleAfter: time.Minute, Interval: time.Minute, MinCacheMiB: 1}
	row := f.recovery(t)
	old := expireModelIdle(t, f.sbx, row.ID)
	release := f.sbx.AcquireExternalSession(row.ID)

	f.sbx.idleSweep.Sweep(context.Background())
	time.Sleep(20 * time.Millisecond)
	if got := f.recovery(t); got.Status != "running" {
		t.Fatalf("an open IDE connection did not keep the sandbox: %s", got.Status)
	}
	if f.exec.trimCount() != 0 {
		t.Fatal("memory was trimmed under an open IDE connection")
	}
	if err := f.sbx.reclaimLocked(context.Background(), row.ID, true); err == nil {
		t.Fatal("automatic reclaim ignored the open connection")
	}

	f.sbx.recoveryKinds[row.ID] = "snapshot"
	view, err := f.sbx.GetView(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.DestroyAt != nil {
		t.Fatal("no reclaim countdown while a connection is open")
	}

	release()
	if since := f.sbx.reclaimIdleSince(residentRecord(f.recovery(t))); !since.After(old) {
		t.Fatal("closing the last connection must restart the reclaim countdown")
	}
	if since := f.sbx.modelIdleSince(residentRecord(f.recovery(t))); !since.Equal(old) {
		t.Fatal("an IDE disconnect is not model activity")
	}
	view, err = f.sbx.GetView(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.DestroyAt == nil || !view.DestroyAt.After(time.Now()) {
		t.Fatalf("countdown should resume from the disconnect: %v", view.DestroyAt)
	}
	f.sbx.idleSweep.Sweep(context.Background())
	if got := f.recovery(t); got.Status != "running" {
		t.Fatalf("sandbox reclaimed right after the IDE disconnected: %s", got.Status)
	}
}

func TestExternalSessionOpenedDuringSaveAbortsAutomaticRelease(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	idleSince := f.sbx.modelIdleSince(residentRecord(row))
	sb, err := f.sbx.conversationHandle(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.recheckBeforeRelease(context.Background(), residentRecord(row), sb, idleSince, true); err != nil {
		t.Fatalf("idle recheck failed without a connection: %v", err)
	}
	release := f.sbx.AcquireExternalSession(row.ID)
	defer release()
	if err := f.sbx.recheckBeforeRelease(context.Background(), residentRecord(row), sb, idleSince, true); err == nil {
		t.Fatal("a connection opened while saving must abort the automatic release")
	}
	if err := f.sbx.recheckBeforeRelease(context.Background(), residentRecord(row), sb, idleSince, false); err != nil {
		t.Fatalf("manual stop must not be blocked by a connection: %v", err)
	}
}

func TestManualStopSucceedsWhenTheLastIDEDisconnectsDuringSave(t *testing.T) {
	f := newStopFixture(t)
	f.fg.Driver = "e2b"
	row := f.recovery(t)
	release := f.sbx.AcquireExternalSession(row.ID)
	idleSince := f.sbx.modelIdleSince(residentRecord(row))
	sb, err := f.sbx.conversationHandle(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	release() // the user closes the IDE while the archive is written
	if err := f.sbx.recheckBeforeRelease(context.Background(), residentRecord(row), sb, idleSince, false); err != nil {
		t.Fatalf("closing an IDE failed the manual stop: %v", err)
	}
}

func TestSSHProjectOwnerIgnoresSessionStatus(t *testing.T) {
	f := newStopFixture(t)
	id := f.recovery(t).ID
	if err := f.db.Model(&conversationschema.Conversation{}).Where("id = ?", f.id).Update("status", sessionstate.Closed).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.sbx.AuthorizeSSH("alice", id); err != nil {
		t.Fatal(err)
	}
	for _, username := range []string{"", "bob", "root-admin"} {
		if f.sbx.AuthorizeSSH(username, id) == nil {
			t.Fatalf("unauthorized: %s", username)
		}
		if lease, err := f.sbx.AcquireSSH(t.Context(), username, id); err == nil || lease.Forward != nil {
			t.Fatalf("issued a lease to %q", username)
		}
	}
}

func TestDialSSHWaitsForAnIdleSaveHoldingTheRecoveryLock(t *testing.T) {
	f := newStopFixture(t)
	row := f.recovery(t)
	unlock, err := f.sbx.lockSandboxRecovery(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := f.sbx.AcquireSSH(ctx, "alice", row.ID); err == nil {
		t.Fatal("dialing went ahead while a save held the recovery lock")
	}
	if f.sbx.ExternalSessions(row.ID) != 0 {
		t.Fatal("a hold was taken without a connection")
	}
	unlock()
}

func TestConnectionRequiresProjectBinding(t *testing.T) {
	db := newTestDB(t)
	s := newSandboxService(t, db, &dockerState{})
	for _, row := range []sandboxschema.Sandbox{
		{Name: "empty-project", ProjectID: "", ProjectOwner: "alice"},
		{Name: "missing-owner", ProjectID: "shop"},
		{Name: "cleanup", ProjectID: "other", ProjectOwner: "alice", CleanupPending: true},
	} {
		row.Status = sandboxstate.SandboxStatusRunning
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.AuthorizeSSH("alice", row.ID); err == nil {
			t.Errorf("allowed SSH to %s", row.Name)
		}
		if !row.CleanupPending {
			if got, err := s.ConnectionRecord(t.Context(), row.ID, "alice"); err == nil || got != nil {
				t.Errorf("connection details returned for %s", row.Name)
			}
		}
	}
}
