package session

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	conversationopsapi "github.com/cocofhu/grasp/internal/conversationops/api"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
)

func reasoningPeerAddr(t *testing.T, peer *httptest.Server) (string, int) {
	t.Helper()
	host, rawPort, err := net.SplitHostPort(strings.TrimPrefix(peer.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func TestConversationFixedModelUsesNegotiatedDSHEffortsWithoutMetadata(t *testing.T) {
	selected, effort := "", ""
	available := []string{"quiet", "deep"}
	posts := 0
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "fixture", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/models":
			if chat := request.URL.Query().Get("chat"); chat != "live-dsh-chat" {
				t.Errorf("wrong chat for model settings: %q", chat)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"selected": selected, "reasoningEffort": effort, "reasoningEfforts": available})
		case "/api/model":
			var input struct {
				Model  string `json:"model"`
				Effort string `json:"reasoningEffort"`
			}
			if err := json.NewDecoder(request.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			selected, effort = input.Model, input.Effort
			posts++
			_ = json.NewEncoder(w).Encode(map[string]any{"selected": selected, "reasoningEffort": effort})
		default:
			http.NotFound(w, request)
		}
	}))
	defer peer.Close()
	host, port := reasoningPeerAddr(t, peer)
	conversation, _, fg, _ := newConversationFixture(t, 0, 3)
	fg.SeedSession("live-dsh", peer.Listener.Addr().String())
	connection := modelconfigtest.Connection{ID: "dsh-live", State: "active", Models: []modelrouting.Model{{ID: "kimi"}}}
	if err := conversation.db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	configuration := modelconfigtest.Configuration{ID: "sandbox-fixture", State: "active", Backend: "deepseek_harness", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: "kimi"}}
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := conversation.agents.Get("agentA")
	agent.AcpBackend = "deepseek_harness"
	if err := conversationFixtureAgentCatalog(conversation).Save(agent); err != nil {
		t.Fatal(err)
	}
	sandboxRow := sandboxschema.Sandbox{Name: sandboxtest.LocalID("live-dsh"), Host: host, ACPPort: port, Token: "fixture", Status: "running", Profile: "agentA"}
	if err := conversation.db.Create(&sandboxRow).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: "live-reasoning", ChatID: "live-dsh-chat", UserID: "alice", AgentName: "agentA", Status: models.ConversationStatusRunning, SandboxID: sandboxRow.ID,
		InitialConfigurationID: configuration.ID, CurrentConfigurationID: configuration.ID, AppliedConfigurationID: configuration.ID}
	if err := conversation.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	view, err := conversation.Get(ctx, row.ID, "alice")
	if err != nil || !reflect.DeepEqual(view.ReasoningEfforts, []string{"quiet", "deep"}) {
		t.Fatalf("missing negotiated choices: %+v %v", view, err)
	}
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("deep"), nil)
	if err != nil || view.CurrentModelID != "" || view.CurrentReasoningEffort != "deep" || posts != 0 {
		t.Fatalf("effort-only changed model or applied too early: %+v posts=%d err=%v", view, posts, err)
	}
	selected = "not-configured"
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("quiet"), nil); err == nil {
		t.Fatal("live options from another model were accepted")
	}
	selected = ""
	connection.Models[0].ReasoningEfforts = []string{"invented", "quiet"}
	if err := conversation.db.Save(&connection).Error; err != nil {
		t.Fatal(err)
	}
	view, err = conversation.Get(ctx, row.ID, "alice")
	if err != nil || !reflect.DeepEqual(view.ReasoningEfforts, []string{"quiet", "deep"}) {
		t.Fatalf("stale metadata replaced live choices: %+v %v", view, err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("invented"), nil); err == nil {
		t.Fatal("stale metadata granted a non-advertised effort")
	}
	available = []string{}
	view, err = conversation.Get(ctx, row.ID, "alice")
	if err != nil || view.ReasoningEfforts == nil || len(view.ReasoningEfforts) != 0 {
		t.Fatalf("empty live capability must override stale metadata: %+v %v", view, err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("quiet"), nil); err == nil {
		t.Fatal("empty live capabilities did not block effort")
	}
	available = []string{"quiet", "deep"}
	no := false
	connection.Models[0].Capabilities.Reasoning = &no
	if err := conversation.db.Save(&connection).Error; err != nil {
		t.Fatal(err)
	}
	view, err = conversation.Get(ctx, row.ID, "alice")
	if err != nil || len(view.ReasoningEfforts) != 0 {
		t.Fatalf("explicit non-reasoning capability ignored: %+v %v", view, err)
	}
	if _, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("quiet"), nil); err == nil {
		t.Fatal("live options overrode explicit non-support")
	}
}

func TestConversationTargetDSHGroupDoesNotBorrowAnotherRoutesLiveEfforts(t *testing.T) {
	for _, currentBackend := range []string{"claude_code", "deepseek_harness"} {
		t.Run(currentBackend, func(t *testing.T) {
			peer := httptest.NewServer(http.HandlerFunc(serveEmptyEffortChoices))
			defer peer.Close()
			host, port := reasoningPeerAddr(t, peer)
			conversation, _, fg, db := newConversationFixture(t, 0, 3)
			fg.SeedSession("old-live-route", peer.Listener.Addr().String())
			connection := modelconfigtest.Connection{ID: "target-account", State: "active", Models: []modelrouting.Model{{ID: "same-model", ReasoningEfforts: []string{"low", "high"}}}}
			if err := db.Create(&connection).Error; err != nil {
				t.Fatal(err)
			}
			current := modelconfigtest.Configuration{ID: "sandbox-fixture", State: "active", Backend: clicatalog.Backend(currentBackend), Binding: modelrouting.Binding{Kind: "platform", CredentialID: "k", ModelID: "same-model"}}
			target := modelconfigtest.Configuration{ID: "target-dsh", State: "active", Backend: "deepseek_harness", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: "same-model"}}
			for _, configuration := range []modelconfigtest.Configuration{current, target} {
				if err := db.Save(&configuration).Error; err != nil {
					t.Fatal(err)
				}
			}
			agent, _ := conversation.agents.Get("agentA")
			agent.AcpBackend = clicatalog.Backend(currentBackend)
			agent.ModelBinding.ConfigurationIDs = []string{current.ID, target.ID}
			conversationFixtureAgentCatalog(conversation).SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
				if binding.ConfigurationID == target.ID {
					return string(target.Backend), nil
				}
				return currentBackend, nil
			})
			if err := conversationFixtureAgentCatalog(conversation).Save(agent); err != nil {
				t.Fatal(err)
			}
			sandboxRow := sandboxschema.Sandbox{Name: sandboxtest.LocalID("old-live-route"), Host: host, ACPPort: port, Token: "fixture", Status: "running", Profile: "agentA"}
			if err := db.Create(&sandboxRow).Error; err != nil {
				t.Fatal(err)
			}
			row := conversationschema.Conversation{ID: "target-reasoning", UserID: "alice", AgentName: "agentA", Status: models.ConversationStatusRunning, SandboxID: sandboxRow.ID,
				InitialConfigurationID: current.ID, CurrentConfigurationID: current.ID, AppliedConfigurationID: current.ID}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			view, err := conversation.SetCurrentModelRouteSettings(context.Background(), row.ID, "alice", &target.ID, effortPointer(""), effortPointer("low"), nil)
			if err != nil || view.CurrentConfigurationID != target.ID || view.CurrentReasoningEffort != "low" || view.AppliedConfigurationID != current.ID || !reflect.DeepEqual(view.ReasoningEfforts, []string{"low", "high"}) {
				t.Fatalf("target group inherited another route's empty live capabilities: view=%+v err=%v", view, err)
			}
		})
	}
}

func prepareConversationEfforts(t *testing.T, conversation *Service) {
	t.Helper()
	connection := modelrouting.Connection{ID: "effort-connection", State: "active", ProviderID: "fixture", Protocol: modelrouting.ProtocolResponses, Models: []modelrouting.Model{
		{ID: "primary", ReasoningEfforts: []string{"low", "high"}},
		{ID: "aux", ReasoningEfforts: []string{"high", "ultra"}},
		{ID: "fixed"},
	}}
	if err := conversation.db.Create((*modelconfigtest.Connection)(&connection)).Error; err != nil {
		t.Fatal(err)
	}
	configuration := modelconfigtest.Configuration{ID: "sandbox-fixture", State: "active", Backend: "codex", Binding: modelrouting.Binding{Kind: "connection", ConnectionID: connection.ID, ModelID: "primary", AuxiliaryModelIDs: []string{"aux", "fixed"}}}
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := conversation.agents.Get("agentA")
	agent.AcpBackend = "codex"
	agent.Env[runtime.EnvACPBridgeReasoningEffort] = "inherited-effort"
	if err := conversationFixtureAgentCatalog(conversation).Save(agent); err != nil {
		t.Fatal(err)
	}
	conversation.sbx.(*conversationFixtureResident).resolve = func(backend string, _ *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{Backend: clicatalog.Backend(backend), Binding: configuration.Binding, CredentialID: "fixture", Secret: "test-key", Connection: &connection}, nil
	}
}

func effortPointer(value string) *string { return &value }

func TestConversationReasoningChoicesValidateWithoutChangingAgent(t *testing.T) {
	conversation, _, _, _ := newConversationFixture(t, 0, 3)
	prepareConversationEfforts(t, conversation)
	before, _ := conversation.agents.Get("agentA")
	row := &conversationschema.Conversation{ID: "settings", UserID: "alice", AgentName: "agentA", Status: models.ConversationStatusRunning, CurrentModelID: "aux", CurrentReasoningEffort: "high"}
	if err := conversation.db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	view, err := conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("ultra"), nil)
	if err != nil || view.CurrentModelID != "aux" || view.CurrentReasoningEffort != "ultra" || !reflect.DeepEqual(view.ReasoningEfforts, []string{"high", "ultra"}) {
		t.Fatalf("effort-only: view=%+v err=%v", view, err)
	}
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, effortPointer("primary"), nil, nil)
	if err != nil || view.CurrentModelID != "" || view.CurrentReasoningEffort != "" {
		t.Fatalf("incompatible effort must reset: view=%+v err=%v", view, err)
	}
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer("high"), nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, effortPointer("aux"), nil, nil)
	if err != nil || view.CurrentReasoningEffort != "high" {
		t.Fatalf("compatible effort lost: %+v %v", view, err)
	}
	_, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, effortPointer("fixed"), effortPointer("ultra"), nil)
	var inputErr *ConversationError
	if !errors.As(err, &inputErr) || inputErr.Code != "reasoning_effort_unavailable" {
		t.Fatalf("unadvertised effort accepted: %v", err)
	}
	got, _ := conversation.Require(row.ID, "alice")
	if got.CurrentModelID != "aux" || got.CurrentReasoningEffort != "high" {
		t.Fatalf("invalid request wrote settings: %+v", got)
	}
	view, err = conversation.SetCurrentModelRouteSettings(ctx, row.ID, "alice", nil, nil, effortPointer(""), nil)
	if err != nil || view.CurrentModelID != "aux" || view.CurrentReasoningEffort != "" {
		t.Fatalf("explicit reset: %+v %v", view, err)
	}
	after, _ := conversation.agents.Get("agentA")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("session settings wrote the Agent")
	}
}

func TestConversationCreateReasoningRejectsBeforeWritingAndRestoresOnRestart(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	conversation, _, gateway, _ := newConversationFixture(t, port, 3)
	prepareConversationEfforts(t, conversation)
	projectID := testProject(t, conversation, nil)
	ctx := context.Background()
	if _, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: projectID, AgentName: "agentA", ReasoningEffort: "ultra"}); err == nil {
		t.Fatal("invalid primary effort accepted")
	}
	var count int64
	conversation.db.Model(&conversationschema.Conversation{}).Count(&count)
	if count != 0 {
		t.Fatal("invalid effort created a session")
	}
	view, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: projectID, AgentName: "agentA", InitialModelID: "aux", ReasoningEffort: "ultra"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "opening effort", func() bool {
		row, _ := conversation.Require(view.ID, "alice")
		return row.Status == models.ConversationStatusRunning && row.CurrentReasoningEffort == "ultra" && gateway.LastCreateEnv()[runtime.EnvACPBridgeReasoningEffort] == ""
	})
	if _, err := conversation.Close(ctx, view.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := conversation.Restart(ctx, view.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "restarted effort", func() bool {
		row, _ := conversation.Require(view.ID, "alice")
		return row.Status == models.ConversationStatusRunning && row.CurrentReasoningEffort == "ultra" && gateway.LastCreateEnv()[runtime.EnvACPBridgeReasoningEffort] == ""
	})
	if _, err := conversation.Close(ctx, view.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	reset, err := conversation.Create(ctx, "alice", conversationopsapi.CreateInput{ProjectID: projectID, AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "default effort clears inherited env", func() bool {
		row, _ := conversation.Require(reset.ID, "alice")
		return row.Status == models.ConversationStatusRunning && gateway.LastCreateEnv()[runtime.EnvACPBridgeReasoningEffort] == ""
	})
}

func TestConversationCursorEffortDefaultsToCursorsOwnLevel(t *testing.T) {
	conversation, _, _, _ := newConversationFixture(t, 0, 3)
	var configuration modelconfigtest.Configuration
	if err := conversation.db.First(&configuration, "id = ?", "sandbox-fixture").Error; err != nil {
		t.Fatal(err)
	}
	configuration.Binding.ModelID = "gpt-5.5"
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	row := &conversationapi.Session{ID: "cursor-default", UserID: "alice", AgentName: "agentA", Status: models.ConversationStatusRunning}
	if err := conversation.CreateSession(row); err != nil {
		t.Fatal(err)
	}
	auto := conversation.newTurnExecution(t.Context(), row, time.Now())
	if auto == nil || auto.ReasoningEffort != "medium" || row.CurrentReasoningEffort != "" {
		t.Fatal("missing provider default or changed user's Auto selection")
	}
	other := *row
	other.ID = "cursor-explicit"
	other.CurrentReasoningEffort = "xhigh"
	explicit := conversation.newTurnExecution(t.Context(), &other, time.Now())
	if explicit == nil || explicit.ReasoningEffort != "xhigh" || auto.ReasoningEffort != "medium" {
		t.Fatal("reasoning choice leaked between sessions")
	}
	recovered := conversation.turnExecutionSnapshot(&other, time.Now())
	if recovered == nil || recovered.ReasoningEffort != "xhigh" {
		t.Fatal("recovery changed a frozen effort")
	}
	view, err := conversation.Get(context.Background(), row.ID, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if view.DefaultReasoningEffort != "medium" || !strings.Contains(strings.Join(view.ReasoningEfforts, " "), "xhigh") {
		t.Fatalf("view efforts %v default %q", view.ReasoningEfforts, view.DefaultReasoningEffort)
	}
}

func TestOpenCodeSessionUsesTheSavedVariantWithoutWritingBack(t *testing.T) {
	conversation, _, _, _ := newConversationFixture(t, 0, 3)
	configuration := modelconfigtest.Configuration{ID: "official-opencode", State: "active", Backend: "opencode", Binding: modelrouting.Binding{
		Kind: "platform", CredentialID: "zen", ModelID: "opencode/gpt-5.5",
		ToolSettings: modelrouting.ToolSettings{ModelEfforts: map[string]string{"opencode/gpt-5.5": "high"}},
	}}
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	agent, _ := conversation.agents.Get("agentA")
	agent.AcpBackend = "opencode"
	agent.ModelBinding = &modelrouting.AgentBinding{Kind: "configuration", ConfigurationID: configuration.ID}
	if err := conversationFixtureAgentCatalog(conversation).Save(agent); err != nil {
		t.Fatal(err)
	}
	if got := conversation.selection.ConfiguredOpenCodeEffort(agent, ""); got != "high" {
		t.Fatalf("empty session request did not start from the saved variant: %q", got)
	}
	efforts := conversation.selection.ReasoningEfforts(agent, "opencode/gpt-5.5")
	if !reflect.DeepEqual(efforts, []string{"none", "low", "medium", "high", "xhigh"}) {
		t.Fatalf("official menu: %v", efforts)
	}
	if err := conversation.selection.ValidateEffort(agent, "opencode/gpt-5.5", ""); err != nil {
		t.Fatal(err)
	}
	configuration.Binding.ToolSettings.ModelEfforts["opencode/gpt-5.5"] = "turbo"
	if err := conversation.db.Save(&configuration).Error; err != nil {
		t.Fatal(err)
	}
	efforts = conversation.selection.ReasoningEfforts(agent, "opencode/gpt-5.5")
	if len(efforts) != 0 {
		t.Fatalf("custom level should hide the chat menu: %v", efforts)
	}
	if err := conversation.selection.ValidateEffort(agent, "opencode/gpt-5.5", "turbo"); err != nil {
		t.Fatal(err)
	}
	if err := conversation.selection.ValidateEffort(agent, "opencode/gpt-5.5", "high"); err == nil {
		t.Fatal("chat selected a documented level while the model is fixed")
	}
	if err := conversation.selection.ValidateEffort(agent, "opencode/gpt-5.5", "not a variant"); err == nil {
		t.Fatal("an invented session variant was accepted")
	}
	agent.AcpBackend = "cursor"
	if conversation.selection.ConfiguredOpenCodeEffort(agent, "") != "" || conversation.selection.ReasoningEfforts(agent, "opencode/gpt-5.5") != nil {
		t.Fatal("another coding tool received OpenCode variants")
	}
}

func serveEmptyEffortChoices(w http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/api/login" {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "fixture", Path: "/"})
		_, _ = w.Write([]byte(`{"ok":true}`))
		return
	}
	// Both groups use their primary (selected=""). This must not make
	// the current CLI's empty live choices apply to a requested group.
	_ = json.NewEncoder(w).Encode(map[string]any{"selected": "", "reasoningEffort": "", "reasoningEfforts": []string{}})
}
