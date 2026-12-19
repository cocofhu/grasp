package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/models"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

func TestChatRoutesAreIndependentOfOpeningSelection(t *testing.T) {
	row := &soloapi.Session{InitialModelID: "aux", InitialConfigurationID: "opening"}
	if chatModelID(row) != "" || appliedChatModelID(row) != "" || chatConfigurationID(row) != "" || appliedChatConfigurationID(row) != "" {
		t.Fatal("an explicit default inherited the opening route")
	}
	row.CurrentConfigurationID, row.CurrentModelID = "next", "new"
	row.AppliedConfigurationID, row.AppliedModelID = "running", "active"
	if chatConfigurationID(row) != "next" || chatModelID(row) != "new" || appliedChatConfigurationID(row) != "running" || appliedChatModelID(row) != "active" {
		t.Fatal("the next turn changed the active route")
	}
}

func TestSoloSetCurrentModelRejectsOutsideConfiguration(t *testing.T) {
	solo, _, _, db := newSoloFixture(t, 0, 3)
	insertSoloModelConfig(t, db)
	beforeAgent, ok := solo.agents.Get("agentA")
	if !ok {
		t.Fatal("missing agent")
	}
	var beforeCfg modelconfigtest.Configuration
	if err := db.First(&beforeCfg, "id = ?", "sandbox-fixture").Error; err != nil {
		t.Fatal(err)
	}
	row := &models.SoloSession{
		ID: "s-model", UserID: "alice", AgentName: "agentA", Status: models.SoloStatusRunning,
		InitialModelID: "aux", CurrentModelID: "aux",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	_, err := solo.SetCurrentModelSettings(context.Background(), row.ID, "alice", new("nope"), nil, nil)
	var se *SoloError
	if !errors.As(err, &se) || se.Code != "model_not_in_configuration" {
		t.Fatalf("outside model: %v", err)
	}
	got, err := solo.Require(row.ID, "alice")
	if err != nil || got.CurrentModelID != "aux" {
		t.Fatalf("selection changed on reject: %+v %v", got, err)
	}
	afterAgent, _ := solo.agents.Get("agentA")
	if !reflect.DeepEqual(beforeAgent.ModelBinding, afterAgent.ModelBinding) || !reflect.DeepEqual(beforeAgent.Env, afterAgent.Env) {
		t.Fatal("agent configuration was written")
	}
	var afterCfg modelconfigtest.Configuration
	if err := db.First(&afterCfg, "id = ?", "sandbox-fixture").Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeCfg.Binding, afterCfg.Binding) {
		t.Fatalf("model configuration changed: %+v", afterCfg.Binding)
	}
	if _, err := solo.SetCurrentModelSettings(context.Background(), row.ID, "alice", new("aux2"), nil, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = solo.Require(row.ID, "alice")
	if got.CurrentModelID != "aux2" || got.InitialModelID != "aux" {
		t.Fatalf("stored current: current=%q initial=%q", got.CurrentModelID, got.InitialModelID)
	}
	if err := db.Model(row).Update("status", models.SoloStatusClosed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := solo.SetCurrentModelSettings(context.Background(), row.ID, "alice", new("aux"), nil, nil); err == nil {
		t.Fatal("closed session must reject a model change")
	}
}

type gateChat struct {
	mu      sync.Mutex
	prompts []string
	start   chan struct{}
	goOn    chan struct{}
	once    sync.Once
	block   bool
}

func newGateChat(block bool) *gateChat {
	return &gateChat{start: make(chan struct{}), goOn: make(chan struct{}), block: block}
}

func (g *gateChat) ChatWithTimeout(ctx context.Context, _ uint, text string, _ []models.PromptImage, _ time.Duration, _ *models.ChatExecution, _ func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	g.mu.Lock()
	first := len(g.prompts) == 0
	g.prompts = append(g.prompts, text)
	g.mu.Unlock()
	if first && g.block {
		g.once.Do(func() { close(g.start) })
		select {
		case <-g.goOn:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	return &models.TokenUsage{}, nil, nil
}

func (g *gateChat) Cancel(uint) {}

func (g *gateChat) started() bool {
	select {
	case <-g.start:
		return true
	default:
		return false
	}
}

func (g *gateChat) release() {
	select {
	case <-g.goOn:
	default:
		close(g.goOn)
	}
}

func (g *gateChat) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.prompts)
}

func (g *gateChat) snapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, len(g.prompts))
	copy(out, g.prompts)
	return out
}

func TestSoloResumeSnapshotKeepsKeepNoneSessionFields(t *testing.T) {
	qs := map[string]any{"busy": false, "waiting": 0}
	applySoloResumeSnapshot(qs, &soloapi.Session{
		Status:                 models.SoloStatusClosed,
		Error:                  "会话已关闭",
		SandboxID:              9,
		CurrentModelID:         "model-b",
		CurrentReasoningEffort: "high",
		ModelNotice:            "rolled",
	})
	if qs["status"] != string(models.SoloStatusClosed) || qs["error"] != "会话已关闭" || qs["sandboxId"] != uint(9) {
		t.Fatalf("session snapshot = %#v", qs)
	}
	if qs["currentModelId"] != "model-b" || qs["reasoningEffort"] != "high" || qs["modelNotice"] != "rolled" {
		t.Fatalf("model snapshot = %#v", qs)
	}
	applySoloResumeSnapshot(nil, &soloapi.Session{})
	applySoloResumeSnapshot(qs, nil)
}
