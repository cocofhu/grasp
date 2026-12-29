package session

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/agent-loop/chatcmd"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

const (
	sessionDenied   = "session unavailable or permission denied"
	badSessionInput = "invalid session tool arguments"
)

func (s *Service) chatGroup(ctx context.Context, source *conversationapi.Session) ([]conversationapi.Session, error) {
	group, err := s.ChatGroup(ctx, source.ID)
	if err != nil || len(group) == 0 || source.WorkspaceDeleted || source.SpaceID == "" || source.SandboxID == 0 {
		return nil, errors.New(sessionDenied)
	}
	return group, nil
}

// Match native pre-prompt discovery and the signed turn. An unbound or
// detached chat may still run, but receives no collaboration tools.
func (s *Service) chatCapabilities(ctx context.Context, row *conversationapi.Session, caps *grantsapi.AgentCapabilities) (*grantsapi.AgentCapabilities, error) {
	if !caps.HasSessionTools() {
		return caps, nil
	}
	if row.SpaceID == "" || row.SandboxID == 0 || row.WorkspaceDeleted {
		return caps.SessionTools(false, false), nil
	}
	group, err := s.ChatGroup(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if len(group) == 0 {
		return caps.SessionTools(false, false), nil
	}
	main := row.ID == group[0].ID
	return caps.SessionTools(main, !main), nil
}

type sessionAccess struct {
	source *conversationapi.Session
	rows   []conversationapi.Session
}

func (a sessionAccess) main() bool { return a.source.ID == a.rows[0].ID }

func (s *Service) sessionAccess(ctx context.Context, call toolapi.Invocation, grant grantsapi.WorkspaceToolKind) (sessionAccess, bool) {
	var a sessionAccess
	origin, bound := turnqueue.HandoffOrigin(ctx)
	if !bound || origin.SessionID != call.SessionID || call.Restricted {
		return a, false
	}
	source, err := s.toolSource(ctx, call.SessionID, call.Token, grant)
	if err != nil || source.ChatID != origin.ChatID || source.ID != call.SessionID || source.UserID == "" || source.ClosedAt != nil {
		return a, false
	}
	rows, err := s.chatGroup(ctx, source)
	if err != nil {
		return a, false
	}
	return sessionAccess{source, rows}, true
}

// Only cross the main-to-side edge or, for reads, its reverse. The role
// comes from durable membership even if the caller supplies a valid foreign ID.
func (a sessionAccess) peer(id string) bool {
	if id == a.source.ID {
		return false
	}
	if !a.main() {
		return id == a.rows[0].ID
	}
	return slices.ContainsFunc(a.rows[1:], func(r conversationapi.Session) bool { return r.ID == id })
}

func sessionResult(data any) (string, bool) {
	b, err := json.Marshal(data)
	if err != nil {
		return sessionDenied, true
	}
	return string(b), false
}

// Decode exactly the advertised keys. Reject null, unexpected properties,
// blank IDs and implicit type conversions before starting any work.
func fields(args map[string]any, limits map[string]int) (map[string]string, bool) {
	out := make(map[string]string, len(args))
	for k, v := range args {
		str, ok := v.(string)
		if !ok || strings.TrimSpace(str) == "" || strings.ContainsRune(str, 0) || utf8.RuneCountInString(str) > limits[k] {
			return nil, false
		}
		out[k] = str
	}
	return out, true
}

func (s *Service) CreateSessionTool(ctx context.Context, call toolapi.Invocation) (string, bool) {
	in, ok := fields(call.Arguments, map[string]int{"requestId": 128, "agentName": 128, "title": 120, "modelId": 191, "configurationId": 191})
	if !ok || in["agentName"] == "" || in["requestId"] == "" {
		return badSessionInput, true
	}
	a, ok := s.sessionAccess(ctx, call, grantsapi.WorkspaceToolCreateSession)
	if !ok || !a.main() {
		return sessionDenied, true
	}
	parent := a.source
	request := uuid.NewSHA1(uuid.NameSpaceURL, []byte("create_session/"+parent.ID+"/"+in["requestId"])).String()
	args := conversationopsapi.CreateInput{ProjectID: parent.ProjectID, SpaceID: parent.SpaceID, ParentSessionID: parent.ID, SourceSessionID: parent.ID,
		AgentName: in["agentName"], Title: in["title"], InitialModelID: in["modelId"], InitialConfigurationID: in["configurationId"], RequestID: request}
	digest, err := conversationops.ContentDigest(args)
	if err != nil {
		return badSessionInput, true
	}
	row, err := s.reserveSession(ctx, parent.UserID, args, digest, nil)
	if err != nil {
		return "could not create side chat: check agent, model and requestId", true
	}
	s.workspaceChanged(parent.ID)
	// Replays can reveal a later name only through the same projection
	// as list_sessions. A newly created child is absent from that snapshot.
	title := a.creationTitle(row, args.Title)
	return sessionResult(map[string]any{"sessionId": row.ID, "title": title, "status": row.Status})
}

func (a sessionAccess) creationTitle(row *conversationapi.Session, requested string) string {
	for _, visible := range a.rows {
		if visible.ID == row.ID {
			return visible.Title
		}
	}
	if strings.TrimSpace(requested) == "" {
		return row.AgentName
	}
	return row.Title
}

type sessionSummary struct {
	ID      string              `json:"sessionId"`
	Title   string              `json:"title"`
	Main    bool                `json:"main"`
	Status  sessionstate.Status `json:"status"`
	Busy    bool                `json:"busy"`
	Waiting int                 `json:"waiting"`
}

func (s *Service) ListSessionsTool(ctx context.Context, call toolapi.Invocation) (string, bool) {
	if len(call.Arguments) != 0 {
		return badSessionInput, true
	}
	a, ok := s.sessionAccess(ctx, call, grantsapi.WorkspaceToolListSessions)
	if !ok {
		return sessionDenied, true
	}
	rows := a.rows
	if !a.main() {
		// Use the discovery projection for the caller too, never the
		// full user-facing record used to authorize the request.
		i := slices.IndexFunc(rows, func(row conversationapi.Session) bool { return row.ID == a.source.ID })
		if i < 1 {
			return sessionDenied, true
		}
		rows = []conversationapi.Session{a.rows[0], rows[i]}
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	depths, err := s.runtime.PendingStore().Depths(ctx, ids)
	if err != nil || s.requireTool(ctx, call.SessionID, call.Token, grantsapi.ToolListSessions) != nil {
		return sessionDenied, true
	}
	items := make([]sessionSummary, len(rows))
	for i, row := range rows {
		d := depths[row.ID]
		items[i] = sessionSummary{row.ID, row.Title, i == 0, row.Status, d.Busy, d.Waiting}
	}
	return sessionResult(map[string]any{"sessions": items, "currentSessionId": call.SessionID})
}

func (s *Service) SendMessageTool(ctx context.Context, call toolapi.Invocation) (string, bool) {
	in, ok := fields(call.Arguments, map[string]int{"requestId": 128, "sessionId": 64, "message": grantsapi.HandoffPromptLimit})
	if !ok || len(in) != 3 || chatcmd.Parse(in["message"]).Name != "" {
		return badSessionInput, true
	}
	a, ok := s.sessionAccess(ctx, call, grantsapi.WorkspaceToolSendMessage)
	if !ok || !a.main() || !a.peer(in["sessionId"]) {
		return sessionDenied, true
	}
	key := uuid.NewSHA1(uuid.NameSpaceURL, []byte("send_message/"+a.source.ID+"/"+in["requestId"])).String()
	digest, err := conversationops.ContentDigest(in)
	if err != nil {
		return badSessionInput, true
	}
	turn := &conversationTurn{ClientMessageID: key, Text: in["message"], RequestDigest: digest}
	target, err := s.appendHandoff(ctx, a.source, in["sessionId"], turn, nil)
	if err != nil {
		return "message not accepted: check session, pending review and requestId", true
	}
	s.workspaceChanged(a.source.ID)
	return sessionResult(map[string]any{"sessionId": target.ID, "messageId": turn.ID, "clientMessageId": key, "status": messageapi.ConversationMessageStatusQueued})
}

type dialogueItem struct {
	ID      string                               `json:"id"`
	Role    messageapi.ConversationMessageRole   `json:"role"`
	Content string                               `json:"content"`
	Status  messageapi.ConversationMessageStatus `json:"status,omitempty"`
	TurnID  string                               `json:"turnId,omitempty"`
}

func (s *Service) GetMessagesTool(ctx context.Context, call toolapi.Invocation) (string, bool) {
	args := make(map[string]any, len(call.Arguments))
	const limitKey = "limit"
	const afterKey = "after"
	limit := 20
	for k, v := range call.Arguments {
		if k == afterKey && v == "" {
			continue
		}
		if k != limitKey {
			args[k] = v
			continue
		}
		n, ok := v.(json.Number)
		if !ok {
			return badSessionInput, true
		}
		num, err := strconv.Atoi(n.String())
		if err != nil || num < 1 || num > 50 {
			return badSessionInput, true
		}
		limit = num
	}
	in, ok := fields(args, map[string]int{"sessionId": 64, afterKey: 191})
	if !ok || in["sessionId"] == "" {
		return badSessionInput, true
	}
	id := in["sessionId"]
	a, ok := s.sessionAccess(ctx, call, grantsapi.WorkspaceToolGetMessages)
	if !ok || !a.peer(id) {
		return sessionDenied, true
	}
	// Snapshot queue depth first. Never report an idle queue while omitting
	// the final message that was committed just before a turn settled.
	depth, err := s.runtime.PendingStore().Depths(ctx, []string{id})
	if err != nil {
		return sessionDenied, true
	}
	rows, err := s.DialogueAfter(ctx, id, in[afterKey], limit+1)
	if err != nil {
		return "invalid message cursor or session unavailable", true
	}
	current, ok := s.sessionAccess(ctx, call, grantsapi.WorkspaceToolGetMessages)
	if !ok || !current.peer(id) {
		return sessionDenied, true
	}
	next := in[afterKey]
	items := make([]dialogueItem, 0, limit)
	for _, row := range rows[:min(limit, len(rows))] {
		items = append(items, dialogueItem{row.ID, row.Role, row.Content, row.Status, row.TurnID})
		next = row.ID
	}
	return sessionResult(map[string]any{"sessionId": id, "busy": depth[id].Busy, "waiting": depth[id].Waiting, "messages": items, "nextAfter": next, "hasMore": len(rows) > limit})
}
