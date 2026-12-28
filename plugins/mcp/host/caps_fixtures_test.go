package mcp

import (
	"context"

	"github.com/cocofhu/grasp/plugins/agent-loop/history"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

var (
	capsHistory = &grantsapi.AgentCapabilities{Tools: []string{"read_reference", "get_history"}}
	capsFiles   = &grantsapi.AgentCapabilities{Tools: []string{"register_artifact", "send_artifact"}}
	capsPlain   = &grantsapi.AgentCapabilities{}
	capsClarify = &grantsapi.AgentCapabilities{Tools: []string{"ask_question", "ask_form", "pin_artifact"}}
	capsPreview = &grantsapi.AgentCapabilities{Tools: []string{"set_preview"}}
)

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
	inputs.AgentLoop.CreateSession = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolCreateSession, false }
	inputs.AgentLoop.ListSessions = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolListSessions, false }
	inputs.AgentLoop.SendMessage = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolSendMessage, false }
	inputs.AgentLoop.GetMessages = func(context.Context, toolapi.Invocation) (string, bool) { return grantsapi.ToolGetMessages, false }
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
