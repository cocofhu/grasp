package session

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"gorm.io/gorm"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// BindingLookup reads the current chat and its allocation without starting a worker.
type BindingLookup struct {
	ChatBinding     func(context.Context, string) (conversationapi.ChatBinding, error)
	Residents       sandboxrecords.ResidentLookup
	Agents          agentapi.Getter
	CheckMembership func(context.Context, string) error
}

func projectResident(residents sandboxrecords.ResidentLookup, id uint, projectID, user string) (*sandboxrecord.Resident, error) {
	if id == 0 || residents == nil {
		return nil, nil
	}
	row, err := residents.Get(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil || row == nil {
		return nil, err
	}
	if row.ID != id || !row.MatchesProject(projectID, user) {
		return nil, conversationErr(http.StatusNotFound, conversationcodes.SessionNotFound, "session resource unavailable")
	}
	if row.CleanupPending {
		return nil, nil
	}
	return row, nil
}

// An existing session keeps its namespace after revocation. Only a non-nil
// resident authorizes access to its allocation, which may be paused.
func (b BindingLookup) lookup(ctx context.Context, id, user string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
	if id == "" || b.ChatBinding == nil {
		return conversationapi.ChatBinding{}, nil
	}
	chat, err := b.ChatBinding(ctx, id)
	if err != nil || chat.ID != id {
		return conversationapi.ChatBinding{}, nil
	}
	if !chat.Running || chat.ProjectID == "" || chat.UserID == "" || user != "" && chat.UserID != user {
		return chat, nil
	}
	if b.CheckMembership == nil || b.CheckMembership(ctx, chat.UserID) != nil {
		return chat, nil
	}
	sb, err := projectResident(b.Residents, chat.SandboxID, chat.ProjectID, chat.UserID)
	if err != nil || sb == nil || strings.TrimSpace(sb.Name) == "" {
		return chat, nil
	}
	return chat, sb
}

// Allocation limits the caller to the current session and its optional owner.
func (b BindingLookup) Allocation(ctx context.Context, id, user string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
	chat, sb := b.lookup(ctx, id, user)
	if sb == nil {
		return conversationapi.ChatBinding{}, nil
	}
	return chat, sb
}

func (b BindingLookup) active(ctx context.Context, id string) (conversationapi.ChatBinding, *grantsapi.AgentCapabilities, bool) {
	chat, sb := b.lookup(ctx, id, "")
	if sb == nil || sb.Status != sandboxstate.SandboxStatusRunning || chat.ChatID == "" || chat.ToolToken == "" ||
		slices.Contains(sb.PendingChatReleases, chat.ChatID) || b.Agents == nil {
		return chat, nil, false
	}
	agent, ok := b.Agents.Get(chat.AgentName)
	if !ok || agent.Name != chat.AgentName {
		return chat, nil, false
	}
	return chat, agent.Capabilities, true
}

// Scope supplies only the current incarnation's bearer to the MCP transport.
func (b BindingLookup) Scope(id string) (token string, live, owned bool) {
	chat, _, ok := b.active(context.Background(), strings.TrimSpace(id))
	if !ok {
		return "", false, chat.ID != ""
	}
	return chat.ToolToken, true, true
}

func (b BindingLookup) Capabilities(id string) (*grantsapi.AgentCapabilities, bool) {
	_, caps, ok := b.active(context.Background(), id)
	return caps.Clone(), ok
}

func (b BindingLookup) History(ctx context.Context, id string) (sandboxapi.SessionBinding, bool) {
	chat, _, ok := b.active(ctx, id)
	if !ok {
		return sandboxapi.SessionBinding{}, false
	}
	return sandboxapi.SessionBinding{
		SessionID: chat.ID, UserID: chat.UserID, ProjectID: chat.ProjectID, SandboxID: chat.SandboxID,
		AgentName: chat.AgentName, ChatID: chat.ChatID, ChatVersion: chat.ChatVersion,
	}, true
}
