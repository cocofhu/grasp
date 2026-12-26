package resident

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func (f *stopFixture) attachEchoSSHD(t *testing.T) {
	t.Helper()
	row := f.recovery(t)
	gw, err := f.sbx.mgr.Gateway().Get(context.Background(), row.Name)
	if err != nil {
		t.Fatal(err)
	}
	endpoints := map[string]string{}
	for k, v := range gw.Endpoints {
		endpoints[k] = v
	}
	endpoints["ssh"] = sandboxtest.StartEchoSSHD(t, &ssh.ServerConfig{NoClientAuth: true})
	f.fg.SetEndpoints(row.Name, endpoints)
}

func TestSSHLeaseLossClosesForwardBeforePeerArchive(t *testing.T) {
	f := newStopFixture(t)
	f.attachEchoSSHD(t)
	peer := newSandboxService(t, f.db, &dockerState{})
	peer.mgr = f.sbx.mgr
	peer.SetBackupStore(f.store)
	id := f.recovery(t).ID
	const name = "test:fail-ssh-renewal"
	var reject atomic.Bool
	if err := f.db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "sandboxes" && reject.CompareAndSwap(true, false) {
			_ = tx.AddError(errors.New("lease renewal unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.db.Callback().Update().Remove(name) })
	lease, err := f.sbx.acquireSSH(t.Context(), "alice", id, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	session, requests, err := lease.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go ssh.DiscardRequests(requests)
	if err := peer.PrepareInstallationMaintenance(t.Context()); err == nil || f.exec.archives != 0 {
		t.Fatal("archive started while the forward was live")
	}
	reject.Store(true)
	done := make(chan struct{})
	go func() { _ = lease.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("forward survived lease loss")
	}
	if reject.Load() {
		t.Fatal("renewal never attempted")
	}
	if _, err := session.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{"write-after-loss"})); err == nil {
		t.Fatal("existing channel accepted a write after lease loss")
	}
	if _, _, err := lease.OpenChannel("session", nil); err == nil {
		t.Fatal("stale forward opened a new channel")
	}
	// As with a stalled gateway, no release callback has run on the owner.
	// Wait for the database lease to expire before attempting maintenance.
	waitFor(t, "external lease expiry", func() bool {
		row, err := peer.Get(id)
		return err == nil && len(row.WorkspaceLeases.External) == 0
	})
	if err := peer.PrepareInstallationMaintenance(t.Context()); err != nil {
		t.Fatal(err)
	}
	lease.Release()
	if f.exec.archives != 1 || f.sbx.ExternalSessions(id) != 0 {
		t.Fatalf("archives=%d sessions=%d", f.exec.archives, f.sbx.ExternalSessions(id))
	}
}
