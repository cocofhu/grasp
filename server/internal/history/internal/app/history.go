package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	runmodule "github.com/cocofhu/grasp/internal/run"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/solo"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// ConversationScopeSource resolves a current, authorized sandbox generation.
// Production uses the same resolver as persisted grasp-tool authorization.
type ConversationScopeSource func(runID string) (sandboxapi.PreviewBinding, bool)

type ConversationHistoryService struct {
	db               database.Handle
	binding          ConversationScopeSource
	referenceSources refapi.Module
}

func New(db *gorm.DB, binding ConversationScopeSource) *ConversationHistoryService {
	s := &ConversationHistoryService{db: database.NewHandle(db), binding: binding}
	return s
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

func (s *ConversationHistoryService) sessionForRun(l lang.Tag, runID string) (*models.SoloSession, error) {
	unavailable := errors.New(prompts.Text(l, prompts.HistoryUnavailable, nil))
	db := s.db.For(context.Background())
	if db == nil || s.binding == nil {
		return nil, unavailable
	}
	sb, ok := s.binding(runID)
	if !ok || sb.RunID != runID || !sb.Solo || sb.ThreadID == "" {
		return nil, unavailable
	}
	var session models.SoloSession
	err := db.Where("id = ? AND sandbox_id = ? AND agent_name = ? AND status = ?", sb.ThreadID, sb.ID, sb.Profile, models.SoloStatusRunning).First(&session).Error
	if err != nil {
		return nil, unavailable
	}
	return &session, nil
}

// CanReadConversationHistory checks the same live binding used by the read.
func (s *ConversationHistoryService) CanReadConversationHistory(runID string) bool {
	_, err := s.sessionForRun(lang.Default, runID)
	return err == nil
}

// ReadConversationHistory reads the original message rows; no artifact or
// secondary conversation store is created. Cursors cannot cross session scope.
func (s *ConversationHistoryService) ReadConversationHistory(runID string, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
	session, err := s.sessionForRun(req.Language, runID)
	if err != nil {
		return mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}}, err
	}
	title := session.Title
	if session.ContextID != "" {
		title = prompts.Text(req.Language, prompts.HistoryNewConversation, nil)
	}
	return s.readSession(historyScope{SessionID: session.ID, ContextID: session.ContextID, Title: title}, req)
}

func soloHistoryQuery(db *gorm.DB, sessionID, contextID string) *gorm.DB {
	query := db.Model(&models.SoloMessage{}).Where("session_id = ?", sessionID)
	if contextID != "" {
		query = query.Where("context_id = ?", contextID)
	}
	return query
}

// readSession pages one conversation inside scope. It does not check the
// session status: callers authorize the scope before reading.
func (s *ConversationHistoryService) readSession(scope historyScope, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
	page := mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}, ConversationID: scope.SessionID, Ref: scope.RefID}
	var err error
	if req.View == models.ConversationHistoryViewUnset {
		req.View = models.ConversationHistoryViewSummary
	}
	if req.View != models.ConversationHistoryViewSummary && req.View != models.ConversationHistoryViewMessages {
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
			cursor.RefID != scope.RefID || cursor.SnapshotID == "" || (scope.AnchorID != "" && cursor.SnapshotID != scope.AnchorID) {
			return page, errors.New("invalid history cursor")
		}
	}
	base := soloHistoryQuery(s.db.Connection(), scope.SessionID, scope.ContextID)
	var snapshot models.SoloMessage
	switch {
	case cursor.SnapshotID != "":
		err = base.Session(&gorm.Session{}).Where("id = ?", cursor.SnapshotID).First(&snapshot).Error
	case scope.AnchorID != "":
		err = base.Session(&gorm.Session{}).Where("id = ?", scope.AnchorID).First(&snapshot).Error
	case scope.RefID != "":
		// A reference pinned while the target had no messages stays empty.
		err = gorm.ErrRecordNotFound
	default:
		err = base.Session(&gorm.Session{}).Order("created_at desc, id desc").First(&snapshot).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) && req.Cursor == "" && scope.AnchorID == "" {
		if req.View == models.ConversationHistoryViewSummary {
			page.Summary = prompts.Text(req.Language, prompts.HistorySummaryEmpty, prompts.Args{"Title": scope.Title})
		}
		return page, nil
	}
	if err != nil {
		return page, errors.New("history snapshot unavailable")
	}
	cursor.SnapshotID = snapshot.ID
	page.HistoryVersion = encodeConversationCursor(conversationCursor{Version: version, SessionID: scope.SessionID, SnapshotID: snapshot.ID, RefID: scope.RefID})
	query := base.Session(&gorm.Session{}).Where("created_at < ? OR (created_at = ? AND id <= ?)", snapshot.CreatedAt, snapshot.CreatedAt, snapshot.ID)
	if cursor.BeforeID != "" {
		var before models.SoloMessage
		if err := base.Session(&gorm.Session{}).Where("id = ?", cursor.BeforeID).First(&before).Error; err != nil {
			return page, errors.New("history cursor unavailable")
		}
		query = query.Where("created_at < ? OR (created_at = ? AND id < ?)", before.CreatedAt, before.CreatedAt, before.ID)
	}
	if req.View == models.ConversationHistoryViewSummary {
		var anchors []models.SoloMessage
		if err := base.Session(&gorm.Session{}).Where("role = ? AND (created_at < ? OR (created_at = ? AND id <= ?))", "user", snapshot.CreatedAt, snapshot.CreatedAt, snapshot.ID).
			Order("created_at asc, id asc").Find(&anchors).Error; err != nil {
			return page, err
		}
		page.Summary = RenderContextBrief(req.Language, scope.Title, solo.ProjectInstructions(anchors), scope.readTool())
	}
	var rows []models.SoloMessage
	if err := query.Order("created_at desc, id desc").Limit(req.Limit + 1).Find(&rows).Error; err != nil {
		return page, err
	}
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

// ReadReference reads a product or conversation explicitly attached to the
// current Solo session or workflow run.
func (s *ConversationHistoryService) ReadReference(runID, refID string, req mcp.ConversationHistoryRequest) (mcp.ConversationHistoryPage, error) {
	ref, err := s.attachedReference(req.Language, runID, refID)
	if err != nil {
		return emptyReferencePage(), err
	}
	return s.references().Read(context.Background(), refapi.ReadRequest{RunID: runID, Reference: *ref, Page: req})
}

func emptyReferencePage() mcp.ConversationHistoryPage {
	return mcp.ConversationHistoryPage{Messages: []mcp.ConversationHistoryMessage{}}
}

func (s *ConversationHistoryService) readAttachedSolo(_ context.Context, input refapi.ReadRequest) (mcp.ConversationHistoryPage, error) {
	ref, req := input.Reference, input.Page
	var target models.SoloSession
	if ref.UserID == "" || s.db.Connection().Where("id = ? AND user_id = ?", ref.Target, ref.UserID).First(&target).Error != nil {
		return emptyReferencePage(), errors.New(prompts.Text(req.Language, prompts.HistoryReferenceSessionUnavailable, nil))
	}
	log.Debug().Str("run", input.RunID).Str("ref", ref.ID).Str("target_session", target.ID).Msg("reference_read")
	return s.readSession(historyScope{SessionID: target.ID, Title: target.Title, AnchorID: ref.Anchor, RefID: ref.ID}, req)
}

// ResolveArtifactReference resolves only handles attached to this destination.
// The MCP host checks the destination's live token before calling it.
func (s *ConversationHistoryService) ResolveArtifactReference(l lang.Tag, runID, refID string) (string, int, error) {
	ref, err := s.attachedReference(l, runID, refID)
	if err != nil {
		return "", 0, err
	}
	revision, err := ArtifactReferenceRevision(l, *ref)
	return ref.Target, revision, err
}

func (s *ConversationHistoryService) attachedReference(l lang.Tag, runID, refID string) (*models.MessageReference, error) {
	db := s.db.For(context.Background())
	session, err := s.sessionForRun(l, runID)
	if err == nil {
		ref, err := findAttachedReference(db, session, refID)
		if err != nil {
			return nil, err
		}
		ref.UserID = session.UserID
		return ref, nil
	}
	if db == nil || runID == "" || !runmodule.New(db).ExistsForReference(runID) {
		return nil, err
	}
	refID = strings.TrimSpace(refID)
	if refID == "" {
		return nil, errors.New("ref is required")
	}
	ref, found := runmodule.New(db).AttachedReference(runID, refID)
	if !found {
		return nil, errors.New("ref not attached to this run")
	}
	return ref, nil
}

// findAttachedReference looks up refID among the references persisted on the
// session's own user messages. Nothing else can name a referenced session.
func findAttachedReference(db *gorm.DB, session *models.SoloSession, refID string) (*models.MessageReference, error) {
	refID = strings.TrimSpace(refID)
	if refID == "" {
		return nil, errors.New("ref is required")
	}
	var rows []models.SoloMessage
	if err := soloHistoryQuery(db, session.ID, session.ContextID).Select("id", "message_references").
		Where("role = ? AND message_references LIKE ? ESCAPE ?", "user", "%"+textutil.EscapeLikePattern(refID)+"%", `\`).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		for i := range row.References {
			if row.References[i].ID == refID {
				return &row.References[i], nil
			}
		}
	}
	return nil, errors.New("ref not attached to this conversation")
}

func conversationMessage(l lang.Tag, row models.SoloMessage) mcp.ConversationHistoryMessage {
	images := append([]models.PromptImage(nil), row.Images...)
	for i := range images {
		images[i].Data = ""
	}
	reply := replyOf(l, row.Events)
	return mcp.ConversationHistoryMessage{ID: row.ID, Role: string(row.Role), Content: soloHistoryContent(l, row), Status: string(row.Status), Files: row.Files,
		Error: row.Error, Images: images, CreatedAt: row.CreatedAt, ToolResults: conversationTools(reply), Steers: reply.Steers(), SteerItems: reply.SteerItems()}
}

// replyOf folds a reply's persisted frames. A steer the turn joined has no
// message row of its own; these frames are its only record.
func replyOf(l lang.Tag, events []json.RawMessage) *sandbox.Reply {
	reply := sandbox.NewReply(l)
	for _, raw := range events {
		reply.Add(raw)
	}
	return reply
}

func soloHistoryContent(l lang.Tag, row models.SoloMessage) string {
	return historyContent(l, row.Content, row.Annotations)
}

func historyContent(l lang.Tag, text string, annotations []models.ReactAnnotation) string {
	if len(annotations) == 0 {
		return text
	}
	return models.RenderAnnotatedPrompt(l, text, annotations)
}

// conversationTools reads a reply's tool calls as the transcript showed them,
// with an excerpt of the output of failed ones (never inline image bytes).
func conversationTools(reply *sandbox.Reply) []mcp.ConversationHistoryToolResult {
	var tools []mcp.ConversationHistoryToolResult
	for _, tc := range reply.Tools() {
		if tc.ID == "" || isHistoryRead(tc) {
			continue
		}
		tool := mcp.ConversationHistoryToolResult{ID: tc.ID, Title: tc.Title, Status: string(tc.Status)}
		if tc.Status == models.ToolCallStatusFailed {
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
func isHistoryRead(tc sandbox.ReplyTool) bool {
	title := strings.ToLower(tc.Title)
	return strings.Contains(title, "get_history") || strings.Contains(title, "read_reference") ||
		strings.Contains(tc.Output, `"history_version"`) && strings.Contains(tc.Output, `"conversationId"`)
}

// OwnHistoryTool reads the current conversation back; a referenced one is
// read with read_reference and its handle instead.
const OwnHistoryTool = "grasp-tool.get_history"

// RenderSteers lists the input added while a turn ran, within budget runes;
// the rest is counted for get_history.
func RenderSteers(l lang.Tag, steers []string, budget int) string {
	var b strings.Builder
	for i, steer := range steers {
		line := prompts.Text(l, prompts.HistorySteer, prompts.Args{"Text": historyExcerpt(l, steer, min(2000, budget), OwnHistoryTool)})
		if n := len([]rune(line)); n <= budget {
			b.WriteString(line)
			budget -= n
			continue
		}
		b.WriteString(prompts.Text(l, prompts.HistorySteersOmitted, prompts.Args{"Count": len(steers) - i}))
		break
	}
	return b.String()
}

func historyExcerpt(l lang.Tag, content string, budget int, via string) string {
	runes := []rune(content)
	if len(runes) <= budget {
		return content
	}
	return string(runes[:budget]) + prompts.Text(l, prompts.HistoryExcerpt, prompts.Args{"Tool": via})
}

func RenderContextBrief(l lang.Tag, title string, instructions []solo.Instruction, via string) string {
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.HistorySummaryTask, prompts.Args{"Title": title}))
	b.WriteString(RenderUserInstructions(l, instructions, historySummaryRunes, via))
	b.WriteString(prompts.Text(l, prompts.HistorySummaryFooter, nil))
	return b.String()
}

// Include corrections from the entire conversation, not just its beginning.
// When a ledger itself exceeds budget, retain later user decisions first and
// disclose the missing range instead of silently presenting stale constraints.
func RenderUserInstructions(l lang.Tag, rows []solo.Instruction, budget int, via string) string {
	var parts []string
	omitted := 0
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if budget < 300 {
			omitted = i + 1
			break
		}
		part := prompts.Text(l, prompts.HistoryLedgerItem, prompts.Args{"ID": row.ID, "Content": historyExcerpt(l, historyContent(l, row.Content, row.Annotations), min(2000, budget-200), via)})
		parts = append(parts, part)
		budget -= len([]rune(part))
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.HistoryLedgerHeader, nil))
	if omitted > 0 {
		b.WriteString(prompts.Text(l, prompts.HistoryLedgerOmitted, prompts.Args{"Count": omitted, "From": rows[0].ID, "To": rows[omitted-1].ID, "Tool": via}))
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
func selectHistoryAttachments(rows []models.SoloMessage) []models.PromptImage {
	var picked []models.PromptImage
	seen := make(map[string]struct{})
	var total int64
	for _, row := range rows {
		if len(picked) >= maxHistoryAttachments {
			break
		}
		images := slices.Clone(row.Images)
		for _, steer := range replyOf(lang.EN, row.Events).SteerItems() {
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
func ReadContextPreamble(db *gorm.DB, l lang.Tag, sessionID, exceptMsgID, header, contextID string, compact bool,
	renderReferences func(lang.Tag, []models.MessageReference) string,
) (string, []models.PromptImage, error) {
	base := soloHistoryQuery(db, sessionID, contextID).Where("role <> ? AND id <> ?", "system", exceptMsgID)
	recentLimit, promptBudget, instructionBudget := 12, 32000, 12000
	if compact {
		recentLimit, promptBudget, instructionBudget = 8, 16000, 8000
	}
	var recent, anchors []models.SoloMessage
	if err := base.Session(&gorm.Session{}).Order("created_at desc, id desc").Limit(recentLimit).Find(&recent).Error; err != nil {
		return "", nil, err
	}
	if len(recent) == 0 {
		return "", nil, nil
	}
	if err := base.Session(&gorm.Session{}).Where("role = ?", "user").Order("created_at asc, id asc").Find(&anchors).Error; err != nil {
		return "", nil, err
	}
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return "", nil, err
	}
	history := selectHistoryAttachments(recent)
	resend := make(map[string]struct{}, len(history))
	for _, image := range history {
		resend[image.Ref] = struct{}{}
	}
	var b strings.Builder
	b.WriteString(header)
	b.WriteString(prompts.Text(l, prompts.SoloPreambleIntro, nil))
	b.WriteString(RenderUserInstructions(l, solo.ProjectInstructions(anchors), instructionBudget, OwnHistoryTool))
	var references []models.MessageReference
	for _, row := range anchors {
		references = append(references, row.References...)
	}
	referenceIndex := renderReferences(l, references)
	if compact && len([]rune(referenceIndex)) > 3000 {
		referenceIndex = historyExcerpt(l, referenceIndex, 3000, OwnHistoryTool) + "\n\n"
	}
	b.WriteString(referenceIndex)
	if total > int64(len(recent)) {
		b.WriteString(prompts.Text(l, prompts.SoloOlderOmitted, prompts.Args{"Count": total - int64(len(recent))}))
	}
	// Keep complete recent turns when they fit. Very large individual messages
	// are explicitly marked as excerpts with a stable ID for full retrieval.
	budget := promptBudget - len([]rune(b.String()))
	var parts []string
	for _, row := range recent {
		if budget <= 500 {
			b.WriteString(prompts.Text(l, prompts.SoloRecentOmitted, nil))
			break
		}
		var part strings.Builder
		reply := replyOf(l, row.Events)
		content := historyExcerpt(l, strings.TrimSpace(soloHistoryContent(l, row)), min(budget-200, 8000), OwnHistoryTool)
		role := prompts.Text(l, prompts.SoloRoleUser, nil)
		if row.Role == models.SoloMessageRoleAssistant {
			role = prompts.Text(l, prompts.SoloRoleAssistant, nil)
			part.WriteString(RenderSteers(l, reply.Steers(), min(budget/4, 4000)))
		}
		part.WriteString(prompts.Text(l, prompts.SoloMessage, prompts.Args{"Role": role, "Content": content, "ID": row.ID}))
		for _, image := range row.Images {
			attachment := prompts.Args{"Name": image.Name, "MimeType": image.MimeType, "Ref": image.Ref}
			if _, ok := resend[strings.TrimSpace(image.Ref)]; ok {
				attachment["Dir"] = sandboxAttachmentRoot + strings.TrimPrefix(strings.TrimSpace(image.Ref), "blob:") + "/"
				part.WriteString(prompts.Text(l, prompts.SoloAttachmentResent, attachment))
				continue
			}
			part.WriteString(prompts.Text(l, prompts.SoloAttachment, attachment))
		}
		if row.Status == models.SoloMessageStatusFailed || row.Status == models.SoloMessageStatusStopped {
			part.WriteString(prompts.Text(l, prompts.SoloTurnStatus, prompts.Args{"Status": row.Status, "Error": row.Error}))
		}
		tools := conversationTools(reply)
		for _, tool := range tools[max(0, len(tools)-3):] {
			part.WriteString(prompts.Text(l, prompts.SoloToolResult, prompts.Args{"Title": tool.Title, "Status": tool.Status,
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
