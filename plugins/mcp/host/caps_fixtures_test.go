package mcp

import (
	"context"

	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

var (
	capsHistory = &grantsapi.AgentCapabilities{Tools: []string{"read_reference", "get_history"}}
	capsFiles   = &grantsapi.AgentCapabilities{Tools: []string{"send_file", "register_artifact", "send_artifact"}}
	capsPlain   = &grantsapi.AgentCapabilities{}
	capsClarify = &grantsapi.AgentCapabilities{Tools: []string{"ask_question", "ask_form", "pin_artifact"}}
	capsPreview = &grantsapi.AgentCapabilities{Tools: []string{"set_preview"}}
)

type memoryArtifacts struct {
	data map[string]map[string]string
}

func (m *memoryArtifacts) Save(_ context.Context, sessionID, name, kind, content string) (string, error) {
	if m.data == nil {
		m.data = map[string]map[string]string{}
	}
	if m.data[sessionID] == nil {
		m.data[sessionID] = map[string]string{}
	}
	m.data[sessionID][name] = content
	return "id-" + name, nil
}
func (m *memoryArtifacts) Get(_ context.Context, sessionID, name string) (string, bool) {
	c, ok := m.data[sessionID][name]
	return c, ok
}
func (m *memoryArtifacts) List(_ context.Context, sessionID string) ([]attachments.Info, error) {
	return nil, nil
}
func (m *memoryArtifacts) GetRecord(ctx context.Context, sessionID, name string) (attachments.Artifact, bool, error) {
	content, found := m.Get(ctx, sessionID, name)
	return attachments.Artifact{Content: content}, found, nil
}
func (*memoryArtifacts) ArtifactSession(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func (*memoryArtifacts) ShareArtifact(context.Context, string, string, string, attachments.FileRef, bool) error {
	return attachments.ErrNotFound
}
func (*memoryArtifacts) OpenSessionFile(context.Context, string, attachments.FileRef) (attachments.File, error) {
	return attachments.File{}, attachments.ErrNotFound
}
func (*memoryArtifacts) PinArtifact(context.Context, string, string, attachments.FileRef) error {
	return attachments.ErrNotFound
}

func newToolHost(store toolregistry.ArtifactStore) *Host {
	return newToolHostWithHistory(store, &conversationHistoryFake{})
}

func newToolHostWithHistory(store toolregistry.ArtifactStore, reader *conversationHistoryFake) *Host {
	return newToolHostWithProviders(store, &testFileTools{}, reader)
}

func newFileHost(store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles) *Host {
	return newToolHostWithProviders(store, files, &conversationHistoryFake{})
}

func newToolHostWithProviders(store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles, reader *conversationHistoryFake) *Host {
	return newToolHostWithReferences(store, files, reader, &referenceFake{})
}

func newToolHostWithReferences(store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles, reader *conversationHistoryFake, refs *referenceFake) *Host {
	return installTestTools(store, files, reader, refs, &interactionRecorder{})
}

type interactionRecorder struct {
	sessionID, token string
	questions        []message.ReactQuestion
	forms            []message.ReactForm
	calls            int
	err              error
}

func (r *interactionRecorder) host(store toolregistry.ArtifactStore) *Host {
	return installTestTools(store, &testFileTools{}, &conversationHistoryFake{}, &referenceFake{}, r)
}

func installTestTools(store toolregistry.ArtifactStore, files toolregistry.ArtifactFiles, reader *conversationHistoryFake, refs *referenceFake, saved *interactionRecorder) *Host {
	h := NewTransport()
	inputs := h.ToolInputs()
	inputs.Conversation.StoreInteraction = func(_ context.Context, id, token string, questions []message.ReactQuestion, forms []message.ReactForm) error {
		saved.calls++
		saved.sessionID, saved.token = id, token
		saved.questions, saved.forms = questions, forms
		return saved.err
	}
	inputs.Projects.WorkspaceCreate = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolWorkspaceCreate, false }
	inputs.AgentLoop.ListHandoffTargets = func(context.Context, toolapi.Invocation) (string, bool) {
		return grantsapi.ToolListHandoffTargets, false
	}
	inputs.AgentLoop.AgentHandoff = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolAgentHandoff, false }
	if refs != nil {
		toolregtest.SetReferences(&inputs, refs)
	}
	if reader != nil {
		inputs.Conversation.GetHistory = history.GetHistory(h.RequireSession, reader.ReadConversationHistory)
	}
	toolregtest.SetArtifacts(&inputs, store, files)
	if err := h.InstallTools(inputs); err != nil {
		panic(err)
	}
	return h
}
