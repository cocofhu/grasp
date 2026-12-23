package session

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestChatRoutesAreIndependentOfOpeningSelection(t *testing.T) {
	row := &conversationapi.Session{InitialModelID: "aux", InitialConfigurationID: "opening"}
	if selection.ModelID(row) != "" || selection.AppliedModelID(row) != "" || selection.ConfigurationID(row) != "" || selection.AppliedConfigurationID(row) != "" {
		t.Fatal("an explicit default inherited the opening route")
	}
	row.CurrentConfigurationID, row.CurrentModelID = "next", "new"
	row.AppliedConfigurationID, row.AppliedModelID = "running", "active"
	if selection.ConfigurationID(row) != "next" || selection.ModelID(row) != "new" || selection.AppliedConfigurationID(row) != "running" || selection.AppliedModelID(row) != "active" {
		t.Fatal("the next turn changed the active route")
	}
}

func TestConversationSetCurrentModelRejectsOutsideConfiguration(t *testing.T) {
	conversation, _, _, db := newConversationFixture(t, 0, 3)
	insertConversationModelConfig(t, db)
	beforeAgent, ok := conversation.agents.Get("agentA")
	if !ok {
		t.Fatal("missing agent")
	}
	var beforeCfg modelconfigtest.Configuration
	if err := db.First(&beforeCfg, "id = ?", "sandbox-fixture").Error; err != nil {
		t.Fatal(err)
	}
	row := &conversationschema.Conversation{
		ID: "s-model", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running,
		InitialModelID: "aux", CurrentModelID: "aux",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	_, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, new("nope"), nil, nil)
	var se *ConversationError
	if !errors.As(err, &se) || se.Code != "model_not_in_configuration" {
		t.Fatalf("outside model: %v", err)
	}
	got, err := conversation.Require(row.ID, "alice")
	if err != nil || got.CurrentModelID != "aux" {
		t.Fatalf("selection changed on reject: %+v %v", got, err)
	}
	afterAgent, _ := conversation.agents.Get("agentA")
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
	if _, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, new("aux2"), nil, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = conversation.Require(row.ID, "alice")
	if got.CurrentModelID != "aux2" || got.InitialModelID != "aux" {
		t.Fatalf("stored current: current=%q initial=%q", got.CurrentModelID, got.InitialModelID)
	}
	if err := db.Model(row).Update("status", sessionstate.Closed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", nil, new("aux"), nil, nil); err == nil {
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

func (g *gateChat) ChatWithTimeout(ctx context.Context, _ uint, text string, _ []blob.PromptImage, _ time.Duration, _ *messageapi.ChatExecution, _ func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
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
	return &tokens.TokenUsage{}, nil, nil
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

func TestConversationResumeSnapshotKeepsKeepNoneSessionFields(t *testing.T) {
	qs := map[string]any{"busy": false, "waiting": 0}
	applyConversationResumeSnapshot(qs, &conversationapi.Session{
		Status:                 sessionstate.Closed,
		Error:                  "会话已关闭",
		SandboxID:              9,
		CurrentModelID:         "model-b",
		CurrentReasoningEffort: "high",
		ModelNotice:            "rolled",
	})
	if qs["status"] != string(sessionstate.Closed) || qs["error"] != "会话已关闭" || qs["sandboxId"] != uint(9) {
		t.Fatalf("session snapshot = %#v", qs)
	}
	if qs["currentModelId"] != "model-b" || qs["reasoningEffort"] != "high" || qs["modelNotice"] != "rolled" {
		t.Fatalf("model snapshot = %#v", qs)
	}
	applyConversationResumeSnapshot(nil, &conversationapi.Session{})
	applyConversationResumeSnapshot(qs, nil)
}
