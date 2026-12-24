package main

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	sshgateway "github.com/cocofhu/grasp/plugins/sandbox/ssh"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestStartSSHGateway(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(db)
	keys := identity.NewSSHKeys(db, config.NewBootstrap(t.Context(), config.GetConfig()).Identity)
	sbx := &resident.Service{}

	srv, info, err := startSSHGateway(config.SSHGatewayConfig{}, keys, sbx)
	if srv != nil || info != nil || err != nil {
		t.Fatal("disabled gateway must not start")
	}

	cfg := config.SSHGatewayConfig{
		Enabled: true, Listen: "127.0.0.1:0", PublicHost: "ssh.example.com", PublicPort: 2222,
		HostKeyPath: objecttest.SSHKey(t), MaxConns: 5, MaxConnsPerSandbox: 2, AdminsOnly: true,
	}
	srv, info, err = startSSHGateway(cfg, keys, sbx)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if info.PublicHost != "ssh.example.com" || info.PublicPort != 2222 || !info.AdminsOnly ||
		info.HostKeyFingerprint != srv.HostKeyFingerprint() {
		t.Fatalf("info = %+v", info)
	}

	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	cfg.Listen = busy.Addr().String()
	if _, _, err := startSSHGateway(cfg, keys, sbx); err == nil {
		t.Fatal("an occupied port must fail startup")
	}
	cfg.HostKeyPath = filepath.Join(busy.Addr().String(), "\x00")
	if _, _, err := startSSHGateway(cfg, keys, sbx); err == nil {
		t.Fatal("an unusable host key path must fail startup")
	}
}

type sshAuditLog []auditapi.Record

func (l *sshAuditLog) Record(event auditapi.Record) {
	*l = append(*l, event)
}

func TestProjectSSHAuditRequiresProjectOwner(t *testing.T) {
	var events sshAuditLog
	row := &sandboxrecord.Resident{ProjectOwner: "alice"}
	connected := projectSSHAudit(func(uint) (*sandboxrecord.Resident, error) { return row, nil }, &events)
	alice := sshgateway.Identity{Username: "alice"}
	connected(alice, 1)
	row.ProjectID = ""
	connected(alice, 2)
	row.ProjectID = "shop"
	connected(sshgateway.Identity{Username: "bob"}, 3)
	connected(alice, 4)
	if len(events) != 1 || events[0].Actor.Username != "alice" || events[0].ResourceID != "4" {
		t.Fatalf("project SSH events: %+v", events)
	}
}
