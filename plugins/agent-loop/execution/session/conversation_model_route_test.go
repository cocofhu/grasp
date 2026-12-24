package session

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/modelconfigtest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories"
)

func routeSettingsFixture(t *testing.T) (*Service, conversationschema.Conversation, string) {
	t.Helper()
	base, _, _, db := newConversationFixture(t, 0, 3)
	insertConversationModelConfig(t, db)
	connection := modelconfigtest.Connection{ID: "notification-account", State: "active", Models: []modelrouting.Model{
		{ID: "primary", ReasoningEfforts: []string{"low", "high"}},
		{ID: "aux", ReasoningEfforts: []string{"low", "high"}},
	}}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	other := modelconfigtest.Configuration{ID: "notification-group", Backend: "codex", State: "active", Binding: modelrouting.Binding{
		Kind: "connection", ConnectionID: connection.ID, ModelID: "primary", AuxiliaryModelIDs: []string{"aux"},
	}}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := base.agents.Get("agentA")
	agent.ModelBinding.ConfigurationIDs = []string{"sandbox-fixture", other.ID}
	conversationFixtureAgentCatalog(base).SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
		if binding.ConfigurationID == other.ID {
			return string(other.Backend), nil
		}
		return "cursor", nil
	})
	if err := conversationFixtureAgentCatalog(base).Save(agent); err != nil {
		t.Fatal(err)
	}
	conversation := New(db, nil, base.agents, repositories.New(db, nil, nil))
	row := conversationschema.Conversation{
		ID: "notified-settings", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running,
		InitialConfigurationID: "sandbox-fixture", CurrentConfigurationID: "sandbox-fixture", AppliedConfigurationID: "sandbox-fixture",
		CurrentModelID: "aux", AppliedModelID: "aux",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return conversation, row, other.ID
}

func TestConversationRouteSettingsNotifyViewersWithoutApplyingTheNextTurn(t *testing.T) {
	conversation, row, group := routeSettingsFixture(t)
	db := conversation.db
	var viewers []<-chan turnqueue.Event
	for range 2 {
		viewer, stop, err := conversation.Subscribe(row.ID, "alice", -1, "")
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		<-viewer // Initial queue_state; subsequent events must come from settings saves.
		viewers = append(viewers, viewer)
	}
	expectNoEvents := func() {
		t.Helper()
		for _, viewer := range viewers {
			select {
			case event := <-viewer:
				t.Fatalf("rejected settings change emitted an event: %#v", event)
			default:
			}
		}
	}
	ctx := context.Background()
	aux, high := "aux", "high"
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &group, &aux, &high, nil); err != nil {
		t.Fatal(err)
	}
	expectViewerSelection(t, viewers, group, aux, "codex", high, "model", []string{"low", "high"})
	current, _ := conversation.Require(row.ID, "alice")
	if current.AppliedConfigurationID != row.AppliedConfigurationID || current.AppliedModelID != row.AppliedModelID || current.AppliedReasoningEffort != "" {
		t.Fatal("announcing the selection changed the applied route before the next turn")
	}
	if err := db.Model(&row).Updates(map[string]any{"applied_configuration_id": group, "applied_model_id": aux}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, &high, nil); err != nil {
		t.Fatal(err)
	}
	expectViewerSelection(t, viewers, group, aux, "codex", high, "effort", []string{"low", "high"})
	if err := db.Model(&row).Update("applied_reasoning_effort", high).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, &high, nil); err != nil {
		t.Fatal(err)
	}
	expectViewerSelection(t, viewers, group, aux, "codex", high, "", []string{"low", "high"})
	primary := "primary"
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, &primary, nil, nil); err != nil {
		t.Fatal(err)
	}
	expectViewerSelection(t, viewers, group, "", "codex", high, "model", []string{"low", "high"})
	defaultGroup := ""
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &defaultGroup, &primary, nil, nil); err != nil {
		t.Fatal(err)
	}
	expectViewerSelection(t, viewers, "sandbox-fixture", "", "cursor", "", "model", []string{})
	invalid := "missing-model"
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, &invalid, nil, nil); err == nil {
		t.Fatal("invalid model was accepted")
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "bob", &group, &aux, nil, nil); err == nil {
		t.Fatal("another user changed the selected model")
	}
	const callback = "fail-conversation-settings-notification-write"
	saveErr := errors.New("settings save unavailable")
	if err := db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "conversations" {
			_ = tx.AddError(saveErr)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Update().Remove(callback) })
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &group, &aux, nil, nil); !errors.Is(err, saveErr) {
		t.Fatalf("expected settings write failure, got %v", err)
	}
	expectNoEvents()
}

func TestConversationGroupQualifiedSelectionKeepsDefaultAndChoosesItsTool(t *testing.T) {
	base, _, _, db := newConversationFixture(t, 0, 3)
	insertConversationModelConfig(t, db)
	other := modelconfigtest.Configuration{
		ID: "review-group", Name: "Review", Backend: "claude_code", State: "active",
		Binding: modelrouting.Binding{Kind: "platform", CredentialID: "different-account", ModelID: "primary", AuxiliaryModelIDs: []string{"aux"}},
	}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := base.agents.Get("agentA")
	agent.ModelBinding.ConfigurationIDs = []string{"sandbox-fixture", other.ID}
	conversationFixtureAgentCatalog(base).SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
		if binding.ConfigurationID == other.ID {
			return string(other.Backend), nil
		}
		return "cursor", nil
	})
	if err := conversationFixtureAgentCatalog(base).Save(agent); err != nil {
		t.Fatal(err)
	}
	// No sandbox is needed to exercise API selection and persisted routing.
	conversation := New(db, nil, base.agents, repositories.New(db, nil, nil))
	row := conversationschema.Conversation{
		ID: "qualified-route", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running,
		InitialConfigurationID: "sandbox-fixture", CurrentConfigurationID: "sandbox-fixture", AppliedConfigurationID: "sandbox-fixture",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	primary := "primary"
	view, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &other.ID, &primary, nil, nil)
	if err != nil || view.CurrentConfigurationID != other.ID || view.CurrentModelID != "" || view.Backend != "claude_code" || view.InitialConfigurationID != "sandbox-fixture" {
		t.Fatalf("qualified same primary: %+v, %v", view, err)
	}
	stored, _ := base.agents.Get("agentA")
	if stored.ModelBinding.ConfigurationID != "sandbox-fixture" || stored.AcpBackend != "cursor" {
		t.Fatalf("session switch changed Agent default: %+v", stored)
	}
	// Omitted configuration stays on the selected group, rather than returning
	// to the Agent default when only the model or effort changes.
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, new("aux"), nil, nil)
	if err != nil || view.CurrentConfigurationID != other.ID || view.CurrentModelID != "aux" {
		t.Fatalf("model-only selection lost group: %+v %v", view, err)
	}
	if err := db.Model(&other).Update("state", "disabled").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, new(""), nil, nil); err == nil {
		t.Fatal("disabled selected group was accepted")
	}
	current, _ := conversation.Require(row.ID, "alice")
	if current.CurrentConfigurationID != other.ID {
		t.Fatal("disabled group silently fell back to another account")
	}
	view, err = conversation.Get(ctx, row.ID, "alice")
	if err != nil || view.Backend != "" || len(view.ReasoningEfforts) != 0 {
		t.Fatalf("invalid group borrowed default tool/settings: %+v %v", view, err)
	}
	missing := "not-bound"
	var unbound *ConversationError
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &missing, &primary, nil, nil); !errors.As(err, &unbound) || unbound.Code != agentcodes.ConfigurationNotBound {
		t.Fatalf("unbound group: %v", err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "bob", &missing, &primary, nil, nil); err == nil {
		t.Fatal("another user changed this session")
	}
	defaultGroup := ""
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", &defaultGroup, &primary, nil, nil)
	if err != nil || view.CurrentConfigurationID != "sandbox-fixture" || view.Backend != "cursor" {
		t.Fatalf("explicit default: %+v %v", view, err)
	}
}

func TestConversationKeepsRouteWhenAgentDefaultChanges(t *testing.T) {
	base, _, _, db := newConversationFixture(t, 0, 3)
	old := conversationschema.Conversation{ID: "fixed-model-group", InitialConfigurationID: "sandbox-fixture", CurrentConfigurationID: "sandbox-fixture", AppliedConfigurationID: "sandbox-fixture", UserID: "alice", AgentName: "agentA", Status: sessionstate.Running}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	explicit := conversationschema.Conversation{ID: "already-qualified", UserID: "alice", AgentName: "agentA", InitialConfigurationID: "explicit-opening", CurrentConfigurationID: "explicit-current", AppliedConfigurationID: "explicit-applied"}
	if err := db.Create(&explicit).Error; err != nil {
		t.Fatal(err)
	}
	conversation := New(db, nil, base.agents, repositories.New(db, nil, nil))
	pinned, err := conversation.Require(old.ID, "alice")
	if err != nil || pinned.InitialConfigurationID != "sandbox-fixture" || pinned.CurrentConfigurationID != "sandbox-fixture" || pinned.AppliedConfigurationID != "sandbox-fixture" {
		t.Fatalf("stored route changed: %+v %v", pinned, err)
	}
	qualified, _ := conversation.Require(explicit.ID, "alice")
	if qualified.InitialConfigurationID != explicit.InitialConfigurationID || qualified.CurrentConfigurationID != explicit.CurrentConfigurationID || qualified.AppliedConfigurationID != explicit.AppliedConfigurationID {
		t.Fatalf("explicit group references were rewritten: %+v", qualified)
	}
	newGroup := modelconfigtest.Configuration{ID: "new-default", Backend: "claude_code", State: "active", Binding: modelrouting.Binding{Kind: "platform", ModelID: "another-model"}}
	if err := db.Create(&newGroup).Error; err != nil {
		t.Fatal(err)
	}
	conversationFixtureAgentCatalog(base).SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
		if binding.ConfigurationID == newGroup.ID {
			return "claude_code", nil
		}
		return "cursor", nil
	})
	agent, _ := base.agents.Get("agentA")
	agent.ModelBinding = &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: newGroup.ID, ConfigurationIDs: []string{newGroup.ID, "sandbox-fixture"}}
	if err := conversationFixtureAgentCatalog(base).Save(agent); err != nil {
		t.Fatal(err)
	}
	view, err := conversation.Get(context.Background(), old.ID, "alice")
	if err != nil || view.CurrentConfigurationID != "sandbox-fixture" || view.Backend != "cursor" {
		t.Fatalf("changed default moved existing session to another account: %+v %v", view, err)
	}
}

func TestConversationConfigurationSelectionKeepsCustomLayoutAndRejectsInvalidGroups(t *testing.T) {
	_, _, _, db := newConversationFixture(t, 0, 3)
	configuration := modelconfigtest.Configuration{ID: "other-cli", Backend: "codex", State: "active", Binding: modelrouting.Binding{Kind: "platform"}}
	if err := db.Create(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	agent := agentapi.Agent{AcpBackend: "cursor", Layout: agentapi.AgentLayout{ConfigRoot: profile.DefaultConfigRootForBackend("cursor")}, ModelBinding: &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: "default", ConfigurationIDs: []string{"default", configuration.ID}}}
	selected, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, configuration.ID)
	if err != nil || selected.AcpBackend != "codex" || selected.Layout.ConfigRoot != profile.DefaultConfigRootForBackend("codex") || len(selected.ModelBinding.ConfigurationIDs) != 0 {
		t.Fatalf("execution route: %+v %v", selected, err)
	}
	if agent.AcpBackend != "cursor" || agent.ModelBinding.ConfigurationID != "default" {
		t.Fatal("selection mutated source Agent")
	}
	agent.Layout.ConfigRoot = "/custom/config"
	selected, err = selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, configuration.ID)
	if err != nil || selected.Layout.ConfigRoot != "/custom/config" {
		t.Fatalf("custom config root lost: %+v %v", selected, err)
	}
	if _, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agentapi.Agent{}, configuration.ID); err == nil {
		t.Fatal("unconfigured Agent accepted")
	}
	if err := db.Delete(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, configuration.ID); err == nil {
		t.Fatal("deleted model group accepted")
	}
	var se *ConversationError
	if _, err := selection.SelectConfiguration(modelcatalog.NewSelection(db), agent, "not-bound"); !errors.As(err, &se) {
		t.Fatalf("selection lacks actionable error: %v", err)
	}
}

func expectViewerSelection(t *testing.T, viewers []<-chan turnqueue.Event, group, model, backend, effort, pendingChange string, choices []string) {
	t.Helper()
	for _, viewer := range viewers {
		select {
		case event := <-viewer:
			if _, present := event.Payload["modelNotice"]; present {
				t.Fatalf("unexpected legacy model notice: %#v", event)
			}
			if event.Event != string(ConversationEventModel) || event.Payload["currentConfigurationId"] != group || event.Payload["currentModelId"] != model || event.Payload["backend"] != backend || event.Payload["reasoningEffort"] != effort || event.Payload["pendingChange"] != pendingChange || !reflect.DeepEqual(event.Payload["reasoningEfforts"], choices) {
				t.Fatalf("incomplete settings notification: %#v", event)
			}
		default:
			t.Fatal("successful settings save did not notify every subscribed viewer")
		}
	}
}

// Commit another controller's model choice between route resolution and the
// conditional update, without holding a database transaction across requests.
type interleavedSettings struct {
	conversationrecords.Records
	beforeSave func()
}

func (r *interleavedSettings) SaveCurrentModelSelection(ctx context.Context, row *conversationapi.Session, configuration, model, effort, tier string) (bool, error) {
	if run := r.beforeSave; run != nil {
		r.beforeSave = nil
		run()
	}
	return r.Records.SaveCurrentModelSelection(ctx, row, configuration, model, effort, tier)
}

func TestConcurrentModelAndEffortPatchesKeepBothChoices(t *testing.T) {
	owner, row, group := routeSettingsFixture(t)
	ctx := t.Context()
	if _, err := owner.SetCurrentModelRouteSettings(ctx, row.ID, row.UserID, &group, new("aux"), new("low"), nil); err != nil {
		t.Fatal(err)
	}
	peer := New(owner.db, nil, owner.agents, owner.repositories)
	owner.Records = &interleavedSettings{Records: owner.Records, beforeSave: func() {
		if _, err := peer.SetCurrentModelRouteSettings(ctx, row.ID, row.UserID, nil, new("primary"), nil, nil); err != nil {
			t.Fatal(err)
		}
	}}
	view, err := owner.SetCurrentModelRouteSettings(ctx, row.ID, row.UserID, nil, nil, new("high"), nil)
	if err != nil || view.CurrentConfigurationID != group || view.CurrentModelID != "" || view.CurrentReasoningEffort != "high" {
		t.Fatalf("lost concurrent selection: %+v %v", view, err)
	}
}

func TestIdlePeerSeesModelAndEffortChanges(t *testing.T) {
	owner, row, group := routeSettingsFixture(t)
	peer := New(owner.db, nil, owner.agents, owner.repositories)
	frames, cancel, err := peer.Subscribe(row.ID, row.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	checkQueueFrame(t, frames, "")
	for _, effort := range []string{"low", "high"} {
		if _, err := owner.SetCurrentModelRouteSettings(t.Context(), row.ID, row.UserID, &group, new("aux"), &effort, nil); err != nil {
			t.Fatal(err)
		}
		checkIdlePeerUpdate(t, frames, "sessionChanged")
	}
}
