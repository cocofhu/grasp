package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	recordsapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/transcript"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// ConversationScopeSource resolves a current, authorized sandbox generation.
// Production uses the same resolver as persisted grasp-tool authorization.
type ConversationScopeSource func(ctx context.Context, sessionID string) (sandboxapi.SessionBinding, bool)

type ConversationHistoryService struct {
	reader           transcript.Reader
	binding          ConversationScopeSource
	referenceSources chatref.ReferenceService
}

func New(reader transcript.Reader, binding ConversationScopeSource) *ConversationHistoryService {
	return &ConversationHistoryService{reader: reader, binding: binding}
}

// Version 1 cursors page the caller's own conversation; version 2 cursors
// page a referenced conversation and are bound to that reference.
type conversationCursor struct {
	Version    int    `json:"v"`
	SessionID  string `json:"s"`
	SnapshotID string `json:"h"`
	BeforeID   string `json:"b,omitempty"`
	RefID      string `json:"r,omitempty"`
}

// historyScope is the conversation one read may see. An empty AnchorID reads
// up to the latest message; RefID selects the reference cursor format.
type historyScope struct {
	SessionID string
	ContextID string
	Title     string
	AnchorID  string
	RefID     string
}

func (h historyScope) cursorVersion() int {
	if h.RefID != "" {
		return 2
	}
	return 1
}

func (h historyScope) readTool() string {
	if h.RefID != "" {
		return ReferenceReadTool(h.RefID)
	}
	return OwnHistoryTool
}

func ReferenceReadTool(refID string) string {
	return fmt.Sprintf("grasp-tool.read_reference(ref=%q)", refID)
}

func encodeConversationCursor(cursor conversationCursor) string {
	data, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(data)
}

func (s *ConversationHistoryService) boundSession(ctx context.Context, sessionID string) (*transcript.Session, error) {
	if s.reader == nil || s.binding == nil {
		return nil, i18n.NewError(mcpmsg.HistoryUnavailable, nil)
	}
	binding, ok := s.binding(ctx, sessionID)
	if !ok || binding.SessionID != sessionID || sessionID == "" {
		return nil, recordsapi.ErrReferenceTargetNotFound
	}
	row, err := s.reader.BoundHistorySession(ctx, sessionID, binding.SandboxID, binding.AgentName)
	if err != nil {
		return nil, err
	}
	if row.UserID != binding.UserID || row.ProjectID != binding.ProjectID ||
		row.ChatID != binding.ChatID || row.ChatVersion != binding.ChatVersion {
		return nil, recordsapi.ErrReferenceTargetNotFound
	}
	return row, nil
}

// CanReadConversationHistory checks the same live binding used by the read.
func (s *ConversationHistoryService) CanReadConversationHistory(sessionID string) bool {
	_, err := s.boundSession(context.Background(), sessionID)
	return err == nil
}

// ReadConversationHistory reads the original message rows; no artifact or
// secondary conversation store is created. Cursors cannot cross session scope.
func (s *ConversationHistoryService) ReadConversationHistory(ctx context.Context, sessionID string, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
	session, err := s.boundSession(ctx, sessionID)
	if err != nil {
		return mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}}, errors.New(i18n.Text(req.Language, mcpmsg.HistoryUnavailable, nil))
	}
	title := session.Title
	if session.ContextID != "" {
		title = i18n.Text(req.Language, agentloopmsg.HistoryNewConversation, nil)
	}
	return s.readSession(ctx, historyScope{SessionID: session.ID, ContextID: session.ContextID, Title: title}, req)
}

// readSession pages one conversation inside scope. It does not check the
// session status: callers authorize the scope before reading.
func (s *ConversationHistoryService) readSession(ctx context.Context, scope historyScope, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
	page := mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}, ConversationID: scope.SessionID, Ref: scope.RefID}
	if req.View == messageapi.ConversationHistoryViewUnset {
		req.View = messageapi.ConversationHistoryViewSummary
	}
	if req.View != messageapi.ConversationHistoryViewSummary && req.View != messageapi.ConversationHistoryViewMessages {
		return page, errors.New("view must be summary or messages")
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	if req.Limit < 1 || req.Limit > 50 {
		return page, errors.New("limit must be between 1 and 50")
	}
	version := scope.cursorVersion()
	cursor := conversationCursor{Version: version, SessionID: scope.SessionID, RefID: scope.RefID}
	if req.Cursor != "" {
		if len(req.Cursor) > 4096 {
			return page, errors.New("invalid history cursor")
		}
		data, decodeErr := base64.RawURLEncoding.DecodeString(req.Cursor)
		if decodeErr != nil || json.Unmarshal(data, &cursor) != nil || cursor.Version != version || cursor.SessionID != scope.SessionID ||
			cursor.RefID != scope.RefID || cursor.SnapshotID == "" || (scope.RefID != "" && cursor.SnapshotID != scope.AnchorID) {
			return page, errors.New("invalid history cursor")
		}
	}
	query := transcript.Query{
		SessionID: scope.SessionID, ContextID: scope.ContextID, SnapshotID: cursor.SnapshotID,
		BeforeID: cursor.BeforeID, Limit: req.Limit + 1, IncludeInstructions: req.View == messageapi.ConversationHistoryViewSummary,
	}
	if query.SnapshotID == "" {
		query.SnapshotID = scope.AnchorID
	}
	// A reference pinned while the target had no messages stays empty.
	var result transcript.Page
	if scope.RefID == "" || query.SnapshotID != "" {
		var err error
		result, err = s.reader.HistoryPage(ctx, query)
		if err != nil {
			return page, err
		}
	}
	if result.SnapshotID == "" {
		if query.IncludeInstructions {
			page.Summary = i18n.Text(req.Language, agentloopmsg.HistorySummaryEmpty, i18n.Args{"Title": scope.Title})
		}
		return page, nil
	}
	cursor.SnapshotID = result.SnapshotID
	page.HistoryVersion = encodeConversationCursor(conversationCursor{Version: version, SessionID: scope.SessionID, SnapshotID: result.SnapshotID, RefID: scope.RefID})
	if query.IncludeInstructions {
		page.Summary = RenderContextBrief(req.Language, scope.Title, result.Instructions, scope.readTool())
	}
	rows := result.Messages
	page.HasMore = len(rows) > req.Limit
	if page.HasMore {
		rows = rows[:req.Limit]
	}
	// Newest first until the page is full; the oldest one kept is the cursor.
	newest := make([]mcp.ConversationHistoryMessage, 0, len(rows))
	size := len(page.Summary)
	for i, row := range rows {
		message := conversationMessage(req.Language, row)
		encoded, _ := json.Marshal(message)
		if i > 0 && size+len(encoded) > historyPageBytes {
			rows, page.HasMore = rows[:i], true
			break
		}
		size += len(encoded)
		newest = append(newest, message)
	}
	if page.HasMore {
		cursor.BeforeID = rows[len(rows)-1].ID
		page.NextCursor = encodeConversationCursor(cursor)
	}
	for i := len(newest) - 1; i >= 0; i-- {
		page.Messages = append(page.Messages, newest[i])
	}
	return page, nil
}

// historyPageBytes bounds one history page. Coding agents cut long tool
// results (Codex keeps about 10 KiB) and a cut page is unreadable JSON, so a
// page ends early and next_cursor leads to the rest.
const historyPageBytes = 8 << 10

// historyToolTextRunes bounds the output a failed tool call keeps in history.
// Successful calls keep only their title and status: the reply and the
// workspace carry their outcome, and their output would crowd out messages.
const historyToolTextRunes = 200

// historySummaryRunes bounds the summary view's instruction ledger, leaving
// room for messages within historyPageBytes (CJK takes 3 bytes a rune).
const historySummaryRunes = 2000

// LookupAttached preserves the session and context check for every consumer.
func (s *ConversationHistoryService) LookupAttached(ctx context.Context, l i18n.Tag, sessionID, refID string) (chatref.Attached, error) {
	ref, err := s.attachedReference(ctx, l, sessionID, refID)
	if err != nil {
		return chatref.Attached{}, err
	}
	return chatref.Attached{Reference: *ref, Read: func(ctx context.Context, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
		return s.references().Read(ctx, chatref.ReferenceReadRequest{SessionID: sessionID, Reference: *ref, Page: req})
	}}, nil
}

func emptyReferencePage() mcp.ConversationHistoryPage {
	return mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}}
}

func (s *ConversationHistoryService) readAttachedConversation(ctx context.Context, input chatref.ReferenceReadRequest) (mcp.ConversationHistoryPage, error) {
	ref, req := input.Reference, input.Page
	unavailable := errors.New(i18n.Text(req.Language, agentloopmsg.HistoryReferenceSessionUnavailable, nil))
	if ref.UserID == "" || s.reader == nil {
		return emptyReferencePage(), unavailable
	}
	target, err := s.reader.ReadReferenceTarget(ctx, ref.UserID, ref.Target)
	if err != nil {
		return emptyReferencePage(), unavailable
	}
	log.Debug().Str("session_id", input.SessionID).Str("ref", ref.ID).Str("target_session", target.ID).Msg("reference_read")
	return s.readSession(ctx, historyScope{SessionID: target.ID, Title: target.Title, AnchorID: ref.Anchor, RefID: ref.ID}, req)
}

func (s *ConversationHistoryService) attachedReference(ctx context.Context, l i18n.Tag, sessionID, refID string) (*chatref.Reference, error) {
	session, err := s.boundSession(ctx, sessionID)
	if err != nil {
		return nil, referenceLookupError(l, err)
	}
	refID = strings.TrimSpace(refID)
	if refID == "" {
		return nil, recordsapi.ErrReferenceTargetNotFound
	}
	ref, err := s.reader.AttachedReference(ctx, session.ID, session.ContextID, refID)
	if err != nil {
		return nil, referenceLookupError(l, err)
	}
	ref.UserID = session.UserID
	return ref, nil
}

// Lookup failures reach both read_reference and the download route. Only
// positively missing or out-of-scope targets may be reported as absent.
func referenceLookupError(l i18n.Tag, err error) error {
	if errors.Is(err, recordsapi.ErrReferenceTargetNotFound) {
		return recordsapi.ErrReferenceTargetNotFound
	}
	return errors.New(i18n.Text(l, mcpmsg.HistoryUnavailable, nil))
}

func conversationMessage(l i18n.Tag, row transcript.Message) mcp.ConversationHistoryMessage {
	images := append([]blob.PromptImage(nil), row.Images...)
	for i := range images {
		images[i].Data = ""
	}
	reply := replyOf(row.Events)
	return mcp.ConversationHistoryMessage{ID: row.ID, Role: string(row.Role), Content: conversationHistoryContent(l, row), Status: string(row.Status), Files: row.Files,
		Error: row.Error, Images: images, CreatedAt: row.CreatedAt, ToolResults: conversationTools(reply), Steers: reply.Steers(), SteerItems: reply.SteerItems()}
}

// replyOf folds a reply's persisted frames. A steer the turn joined has no
// message row of its own; these frames are its only record.
func replyOf(events []json.RawMessage) *gateway.Reply {
	reply := gateway.NewReply()
	for _, raw := range events {
		reply.Add(raw)
	}
	return reply
}

func conversationHistoryContent(l i18n.Tag, row transcript.Message) string {
	return historyContent(l, row.Content, row.Annotations)
}

func historyContent(l i18n.Tag, text string, annotations []messageapi.ReactAnnotation) string {
	if len(annotations) == 0 {
		return text
	}
	return messageapi.RenderAnnotatedPrompt(l, text, annotations)
}

// conversationTools reads a reply's tool calls as the transcript showed them,
// with an excerpt of the output of failed ones (never inline image bytes).
func conversationTools(reply *gateway.Reply) []mcp.ConversationHistoryToolResult {
	var tools []mcp.ConversationHistoryToolResult
	for _, tc := range reply.Tools() {
		if tc.ID == "" || isHistoryRead(tc) {
			continue
		}
		tool := mcp.ConversationHistoryToolResult{ID: tc.ID, Title: tc.Title, Status: string(tc.Status)}
		if tc.Status == messageapi.ToolCallStatusFailed {
			tool.Text = tc.Output
			if runes := []rune(tool.Text); len(runes) > historyToolTextRunes {
				tool.Text = string(runes[:historyToolTextRunes]) + "…"
			}
		}
		tools = append(tools, tool)
	}
	return tools
}

// isHistoryRead reports a call that read conversation history back. Such reads
// carry nothing new, and listing them would make every page of a long
// conversation larger than the last. A call through a generic tool runner is
// known by its page, which Output may have truncated into invalid JSON.
func isHistoryRead(tc gateway.ReplyTool) bool {
	title := strings.ToLower(tc.Title)
	return strings.Contains(title, "get_history") || strings.Contains(title, "read_reference") ||
		strings.Contains(tc.Output, `"history_version"`) && strings.Contains(tc.Output, `"conversationId"`)
}

// OwnHistoryTool reads the current conversation back; a referenced one is
// read with read_reference and its handle instead.
const OwnHistoryTool = "grasp-tool.get_history"

// RenderSteers lists the input added while a turn ran, within budget runes;
// the rest is counted for get_history.
func RenderSteers(l i18n.Tag, steers []string, budget int) string {
	var b strings.Builder
	for i, steer := range steers {
		line := i18n.Text(l, agentloopmsg.HistorySteer, i18n.Args{"Text": historyExcerpt(l, steer, min(2000, budget), OwnHistoryTool)})
		if n := len([]rune(line)); n <= budget {
			b.WriteString(line)
			budget -= n
			continue
		}
		b.WriteString(i18n.Text(l, agentloopmsg.HistorySteersOmitted, i18n.Args{"Count": len(steers) - i}))
		break
	}
	return b.String()
}

func historyExcerpt(l i18n.Tag, content string, budget int, via string) string {
	runes := []rune(content)
	if len(runes) <= budget {
		return content
	}
	return string(runes[:budget]) + i18n.Text(l, agentloopmsg.HistoryExcerpt, i18n.Args{"Tool": via})
}

func RenderContextBrief(l i18n.Tag, title string, instructions []conversationturn.Instruction, via string) string {
	var b strings.Builder
	b.WriteString(i18n.Text(l, agentloopmsg.HistorySummaryTask, i18n.Args{"Title": title}))
	b.WriteString(RenderUserInstructions(l, instructions, historySummaryRunes, via))
	b.WriteString(i18n.Text(l, agentloopmsg.HistorySummaryFooter, nil))
	return b.String()
}

// Include corrections from the entire conversation, not just its beginning.
// When a ledger itself exceeds budget, retain later user decisions first and
// disclose the missing range instead of silently presenting stale constraints.
func RenderUserInstructions(l i18n.Tag, rows []conversationturn.Instruction, budget int, via string) string {
	var parts []string
	omitted := 0
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if budget < 300 {
			omitted = i + 1
			break
		}
		part := i18n.Text(l, agentloopmsg.HistoryLedgerItem, i18n.Args{"ID": row.ID, "Content": historyExcerpt(l, historyContent(l, row.Content, row.Annotations), min(2000, budget-200), via)})
		parts = append(parts, part)
		budget -= len([]rune(part))
	}
	var b strings.Builder
	b.WriteString(i18n.Text(l, agentloopmsg.HistoryLedgerHeader, nil))
	if omitted > 0 {
		b.WriteString(i18n.Text(l, agentloopmsg.HistoryLedgerOmitted, i18n.Args{"Count": omitted, "From": rows[0].ID, "To": rows[omitted-1].ID, "Tool": via}))
	}
	for i := len(parts) - 1; i >= 0; i-- {
		b.WriteString(parts[i])
	}
	return b.String()
}

// Attachments from recent turns are re-sent with the preamble: a recreated
// sandbox or a switched coding agent cannot otherwise open them. Bounded so a
// handoff never carries an unbounded upload.
const (
	maxHistoryAttachments     = 8
	MaxHistoryAttachmentBytes = 32 << 20
	// sandboxAttachmentRoot mirrors where the sandbox bridge materializes
	// attachments: one directory per blob id.
	sandboxAttachmentRoot = "/tmp/sbx-attach/"
)

// selectHistoryAttachments picks the newest attachments of rows (newest
// first) within the bounds and returns them oldest first.
func selectHistoryAttachments(rows []transcript.Message) []blob.PromptImage {
	var picked []blob.PromptImage
	seen := make(map[string]struct{})
	var total int64
	for _, row := range rows {
		if len(picked) >= maxHistoryAttachments {
			break
		}
		images := slices.Clone(row.Images)
		for _, steer := range replyOf(row.Events).SteerItems() {
			images = append(images, steer.Attachments...)
		}
		// Steers are in delivery order. Select the newest ones before applying
		// the count and byte limits, then restore chronology across all rows.
		for _, image := range slices.Backward(images) {
			ref := strings.TrimSpace(image.Ref)
			if _, dup := seen[ref]; dup || ref == "" || len(picked) >= maxHistoryAttachments || total+image.SizeBytes > MaxHistoryAttachmentBytes {
				continue
			}
			seen[ref] = struct{}{}
			image.Ref, image.Data, image.History = ref, "", true
			picked = append(picked, image)
			total += image.SizeBytes
		}
	}
	slices.Reverse(picked)
	return picked
}

// ReadContextPreamble also returns the history attachments to re-send with
// the turn, oldest first.
func ReadContextPreamble(reader transcript.Reader, l i18n.Tag, sessionID, exceptMsgID, header, contextID string, compact bool,
	renderReferences func(i18n.Tag, []chatref.Reference) string,
) (string, []blob.PromptImage, error) {
	recentLimit, promptBudget, instructionBudget := 12, 32000, 12000
	if compact {
		recentLimit, promptBudget, instructionBudget = 8, 16000, 8000
	}
	data, err := reader.HistoryPreamble(context.Background(), sessionID, contextID, exceptMsgID, recentLimit)
	if err != nil || len(data.Recent) == 0 {
		return "", nil, err
	}
	recent, total := data.Recent, data.Total
	history := selectHistoryAttachments(recent)
	resend := make(map[string]struct{}, len(history))
	for _, image := range history {
		resend[image.Ref] = struct{}{}
	}
	var b strings.Builder
	b.WriteString(header)
	b.WriteString(i18n.Text(l, agentloopmsg.ConversationPreambleIntro, nil))
	b.WriteString(RenderUserInstructions(l, data.Instructions, instructionBudget, OwnHistoryTool))
	referenceIndex := renderReferences(l, data.References)
	if compact && len([]rune(referenceIndex)) > 3000 {
		referenceIndex = historyExcerpt(l, referenceIndex, 3000, OwnHistoryTool) + "\n\n"
	}
	b.WriteString(referenceIndex)
	if total > int64(len(recent)) {
		b.WriteString(i18n.Text(l, agentloopmsg.ConversationOlderOmitted, i18n.Args{"Count": total - int64(len(recent))}))
	}
	// Keep complete recent turns when they fit. Very large individual messages
	// are explicitly marked as excerpts with a stable ID for full retrieval.
	budget := promptBudget - len([]rune(b.String()))
	var parts []string
	for _, row := range recent {
		if budget <= 500 {
			b.WriteString(i18n.Text(l, agentloopmsg.ConversationRecentOmitted, nil))
			break
		}
		var part strings.Builder
		reply := replyOf(row.Events)
		content := historyExcerpt(l, strings.TrimSpace(conversationHistoryContent(l, row)), min(budget-200, 8000), OwnHistoryTool)
		role := i18n.Text(l, agentloopmsg.ConversationRoleUser, nil)
		if row.Role == messageapi.ConversationMessageRoleAssistant {
			role = i18n.Text(l, agentloopmsg.ConversationRoleAssistant, nil)
			part.WriteString(RenderSteers(l, reply.Steers(), min(budget/4, 4000)))
		}
		part.WriteString(i18n.Text(l, agentloopmsg.ConversationMessage, i18n.Args{"Role": role, "Content": content, "ID": row.ID}))
		for _, image := range row.Images {
			attachment := i18n.Args{"Name": image.Name, "MimeType": image.MimeType, "Ref": image.Ref}
			if _, ok := resend[strings.TrimSpace(image.Ref)]; ok {
				attachment["Dir"] = sandboxAttachmentRoot + strings.TrimPrefix(strings.TrimSpace(image.Ref), "blob:") + "/"
				part.WriteString(i18n.Text(l, agentloopmsg.ConversationAttachmentResent, attachment))
				continue
			}
			part.WriteString(i18n.Text(l, agentloopmsg.ConversationAttachment, attachment))
		}
		if row.Status == messageapi.ConversationMessageStatusFailed || row.Status == messageapi.ConversationMessageStatusStopped {
			part.WriteString(i18n.Text(l, agentloopmsg.ConversationTurnStatus, i18n.Args{"Status": row.Status, "Error": row.Error}))
		}
		tools := conversationTools(reply)
		for _, tool := range tools[max(0, len(tools)-3):] {
			part.WriteString(i18n.Text(l, agentloopmsg.ConversationToolResult, i18n.Args{"Title": tool.Title, "Status": tool.Status,
				"Text": historyExcerpt(l, tool.Text, 1000, OwnHistoryTool)}))
		}
		part.WriteString("\n")
		partText := part.String()
		if len([]rune(partText)) > budget {
			partText = historyExcerpt(l, partText, budget-100, OwnHistoryTool) + "\n\n"
		}
		parts = append(parts, partText)
		budget -= len([]rune(partText))
	}
	for i := len(parts) - 1; i >= 0; i-- {
		b.WriteString(parts[i])
	}
	return b.String(), history, nil
}
