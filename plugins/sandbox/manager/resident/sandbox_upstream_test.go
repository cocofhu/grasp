package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestACPAndIDEUpstream(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	if _, _, _, err := s.acpConnection(ctx, 999); err == nil {
		t.Fatal("missing row ACP")
	}
	if _, _, err := s.IDEUpstream(ctx, 999, "alice"); err == nil {
		t.Fatal("missing row IDE")
	}

	row := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("up-sb"), ProjectID: "up-sb", ProjectOwner: "alice", Status: "running",
		SupportsACP: true, SupportsIDE: true,
		Token: "tok",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ds.fg.RuntimeBinding = "launch-" + row.Name
	ds.setStatus(row.Name, "running")
	ds.fg.SetEndpoints(row.Name, map[string]string{
		"session": "10.0.0.8:34567",
		"ide":     "10.0.0.8:8080",
		"ssh":     "10.0.0.8:2222",
	})

	addr, port, _, err := s.acpConnection(ctx, row.ID)
	if err != nil || addr != "10.0.0.8" || port != 34567 {
		t.Fatalf("SessionConnection: %q %v", addr, err)
	}
	if _, _, err := s.IDEUpstream(ctx, row.ID, "bob"); err == nil {
		t.Fatal("another owner received the IDE dialer")
	}
	ide, password, err := s.IDEUpstream(ctx, row.ID, row.ProjectOwner)
	if err != nil || ide == nil || password != row.Token {
		t.Fatal("missing authorized IDE", err)
	}
	if c, err := ide(ctx); err == nil {
		_ = c.Close()
		t.Fatal("dialed advertised IDE address")
	}

	ds.fg.SetEndpoints(row.Name, map[string]string{"session": "[::1]:12345"})
	if got, port, _, err := s.acpConnection(ctx, row.ID); err != nil || got != "::1" || port != 12345 {
		t.Fatalf("changed session address: %q %v", got, err)
	}
	for _, malformed := range []string{"invalid", ":1234", "localhost:0", "localhost:65536", "localhost:x"} {
		ds.fg.SetEndpoints(row.Name, map[string]string{"session": malformed})
		if got, _, _, err := s.acpConnection(ctx, row.ID); err == nil || got != "" {
			t.Fatalf("invalid session address %q accepted as %q", malformed, got)
		}
	}

	// A registered guest without a live allocation has no IDE.
	row2 := sandboxschema.Sandbox{Name: sandboxtest.LocalID("up-sb2"), ProjectID: "up-sb2", ProjectOwner: "alice", Status: "running", SupportsACP: true}
	db.Create(&row2)
	if _, _, err := s.IDEUpstream(ctx, row2.ID, row2.ProjectOwner); err == nil {
		t.Fatal("expected no code-server error")
	}

	// Never trust a stale listener after an allocation changes.
	row3 := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("up-sb3"), ProjectID: "up-sb3", ProjectOwner: "alice", Status: "running",
		SupportsIDE: true,
	}
	db.Create(&row3)
	ds.fg.RuntimeBinding = "launch-" + row3.Name
	ds.setStatus(row3.Name, "running")
	ds.fg.SetEndpoints(row3.Name, map[string]string{
		"session": "192.168.1.9:1",
		"ssh":     "192.168.1.9:22",
	})
	ide2, _, err := s.IDEUpstream(ctx, row3.ID, row3.ProjectOwner)
	if err != nil || ide2 == nil {
		t.Fatal("IDE depended on a listener", err)
	}
	if conn, err := ide2(ctx); err == nil {
		_ = conn.Close()
		t.Fatal("IDE fell back to another guest")
	}
}

func TestSandboxServiceManager(t *testing.T) {
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	if s.Manager() == nil {
		t.Fatal("Manager")
	}
}
