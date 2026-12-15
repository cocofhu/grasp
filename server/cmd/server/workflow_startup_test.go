package main

import (
	"context"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
	runmodule "github.com/cocofhu/grasp/internal/run"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

type takeoverRecords struct {
	engine.SessionRunRecords
	eng     *engine.Engine
	retries int
}

func (r *takeoverRecords) RequeueInterrupted(ctx context.Context) error {
	r.retries = r.eng.AutoRetryMax()
	return r.SessionRunRecords.RequeueInterrupted(ctx)
}

func TestWorkflowTakeoverUsesEffectiveRetryLimit(t *testing.T) {
	t.Setenv("GRASP_NODE_AUTO_RETRY", "")
	defer sandbox.SetDefaultMemoryMB(sandbox.DefaultMemoryMB())
	defer sandbox.SetAgentIdleTimeout(sandbox.AgentIdleTimeout())
	db := persistenceDB(t)
	if err := db.AutoMigrate(&models.Setting{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Setting{Key: workspaceapi.KeyNodeAutoRetryMax, Value: "1"}).Error; err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Sandbox.MaxSandboxes = 1
	settings := workspace.NewSettingsService(db, nil, nil, func() *config.Config { return cfg })
	arts := artifact.NewLegacyService(db)
	eng := engine.New(db, mcp.NewHost(arts), arts, 1, modelconfig.NewSelection(db), nil, nil)
	records := &takeoverRecords{SessionRunRecords: runmodule.NewSessionExecution(db), eng: eng}
	eng.SessionRecords = records
	defer eng.Close()
	startWorkflowEngine(eng, settings, nil)
	if records.retries != 1 {
		t.Fatalf("retry limit at takeover = %d, want 1", records.retries)
	}
}
