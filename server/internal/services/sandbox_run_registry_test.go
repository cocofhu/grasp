package services

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

func TestRunSandboxRegistryAdoptsReservedRow(t *testing.T) {
	db := newTestDB(t)
	svc := newSandboxService(t, db, &dockerState{})
	svc.SetMaxSandboxes(1)
	var registry runtime.SandboxRegistry = sandboxops.NewRunRegistry(svc)
	begin := registry.(runtime.RunSandboxBeginner)
	if _, ok := registry.(runtime.RunSandboxRetirer); !ok {
		t.Fatal("run registry no longer supports retirement")
	}
	if _, ok := registry.(runtime.RunSandboxRecovery); !ok {
		t.Fatal("run registry no longer supports recovery")
	}
	if _, ok := registry.(runtime.RunSandboxLogArchiver); !ok {
		t.Fatal("run registry no longer supports archiving")
	}

	info := runtimeInfo("registered-placeholder")
	info.Token = "fixture-token"
	info.Shared = true
	if err := begin.BeginRunSandbox(info); err != nil {
		t.Fatal(err)
	}
	var reserved models.Sandbox
	if err := db.Where("name = ?", info.Name).First(&reserved).Error; err != nil {
		t.Fatal(err)
	}
	if reserved.Status != models.SandboxStatusCreating || !svc.isBusyRow(residentRecord(&reserved)) {
		t.Fatalf("reservation status = %q, active = %v", reserved.Status, svc.isBusyRow(residentRecord(&reserved)))
	}
	if err := begin.BeginRunSandbox(runtimeInfo("reserved-capacity-follower")); !errors.Is(err, runtime.ErrSandboxCapacity) {
		t.Fatalf("admission during reservation = %v", err)
	}

	info.Name = "registered-provider-name"
	info.Token = ""
	info.Shared = false
	registry.RegisterRunSandbox(info)
	var active models.Sandbox
	if err := db.First(&active, reserved.ID).Error; err != nil {
		t.Fatal(err)
	}
	if active.Name != info.Name || active.Status != models.SandboxStatusRunning ||
		active.Token != reserved.Token || !active.Shared || !svc.isBusyRow(residentRecord(&active)) || svc.isBusyRow(residentRecord(&reserved)) {
		t.Fatalf("adopted sandbox id=%d name=%q status=%q shared=%v active=%v placeholderActive=%v tokenRetained=%v",
			active.ID, active.Name, active.Status, active.Shared, svc.isBusyRow(residentRecord(&active)), svc.isBusyRow(residentRecord(&reserved)), active.Token == reserved.Token)
	}
}
