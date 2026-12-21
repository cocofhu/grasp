package resident

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func TestACPAndIDEUpstream(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	ctx := context.Background()

	if _, _, _, err := s.acpConnection(ctx, 999); err == nil {
		t.Fatal("missing row ACP")
	}
	if _, err := s.IDEUpstream(ctx, 999); err == nil {
		t.Fatal("missing row IDE")
	}

	row := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("up-sb"), ProjectID: new("up-sb"), ProjectOwner: "alice", Status: "running",
		SupportsACP: true, SupportsIDE: true,
		Token: "tok",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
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
	ide, err := s.IDEUpstream(ctx, row.ID)
	if err != nil || ide != "10.0.0.8:8080" {
		t.Fatalf("IDEUpstream: %q %v", ide, err)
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
	row2 := sandboxschema.Sandbox{Name: sandboxtest.LocalID("up-sb2"), ProjectID: new("up-sb2"), ProjectOwner: "alice", Status: "running", SupportsACP: true}
	db.Create(&row2)
	if _, err := s.IDEUpstream(ctx, row2.ID); err == nil {
		t.Fatal("expected no code-server error")
	}

	// Never trust a stale listener after an allocation changes.
	row3 := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("up-sb3"), ProjectID: new("up-sb3"), ProjectOwner: "alice", Status: "running",
		SupportsIDE: true,
	}
	db.Create(&row3)
	ds.setStatus(row3.Name, "running")
	ds.fg.SetEndpoints(row3.Name, map[string]string{
		"session": "192.168.1.9:1",
		"ssh":     "192.168.1.9:22",
	})
	ide2, err := s.IDEUpstream(ctx, row3.ID)
	if err == nil || ide2 != "" {
		t.Fatalf("IDE fallback: %q %v", ide2, err)
	}
}

func TestSandboxServiceManager(t *testing.T) {
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	if s.Manager() == nil {
		t.Fatal("Manager")
	}
}
