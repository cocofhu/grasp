package services

import (
	"fmt"
	"sort"
	"strings"
	"time"

	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	"gorm.io/gorm"
)

// pendingGateScope restricts to unresolved gates whose node is still
// waiting_human on a non-terminal run. Dangling unresolved rows after the node
// left waiting must not re-enter the approvals inbox or context.
func pendingGateScope(db *gorm.DB) *gorm.DB {
	return db.Joins("JOIN runs ON runs.id = gates.run_id").
		Joins("JOIN state_runs ON state_runs.run_id = gates.run_id AND state_runs.node_id = gates.node_id AND state_runs.iteration = gates.iteration").
		Where("gates.resolved = ? AND state_runs.status = ? AND runs.status NOT IN ?",
			false, models.NodeRunStatusWaitingHuman, models.TerminalRunStatuses())
}

func nodeLabel(g models.Graph, nodeID string) string {
	if label := workflowgraph.GraphNodeLabel(g, nodeID); label != "" {
		return label
	}
	return nodeID
}

func latestMessageAt(msgs []models.ReactMessage, fallback time.Time) time.Time {
	var latest time.Time
	for _, m := range msgs {
		if t, err := time.Parse(time.RFC3339, m.At); err == nil && t.After(latest) {
			latest = t
		}
	}
	if latest.IsZero() {
		return fallback
	}
	return latest
}

// GateShareInboxStatus is leak-free share-link state for Inbox chips (no token).
type GateShareInboxStatus struct {
	State            string     `json:"state"`
	TTLTier          string     `json:"ttlTier,omitempty"`
	PermissionPreset string     `json:"permissionPreset,omitempty"`
	ExpiresAt        *time.Time `json:"expiresAt,omitempty"`
	RemainingSec     *int64     `json:"remainingSec,omitempty"`
	UsedAt           *time.Time `json:"usedAt,omitempty"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	CanCreate        bool       `json:"canCreate"`
	CanManage        bool       `json:"canManage"`
	HasPass          bool       `json:"hasPass"`
	HasFail          bool       `json:"hasFail"`
}

// GateInboxItem is a pending gate in the unified inbox (GET /gates).
type GateInboxItem struct {
	Type              models.InboxItemType  `json:"type"`
	RunID             string                `json:"runId"`
	NodeID            string                `json:"nodeId"`
	Iteration         int                   `json:"iteration"`
	WorkflowID        string                `json:"workflowId"`
	WorkflowName      string                `json:"workflowName"`
	RunTitle          string                `json:"runTitle,omitempty"`
	Title             string                `json:"title"`
	BodyMd            string                `json:"bodyMd"`
	Actions           []models.GateAction   `json:"actions"`
	Form              []models.GateField    `json:"form"`
	UpstreamNodeID    string                `json:"upstreamNodeId,omitempty"`
	UpstreamIteration int                   `json:"upstreamIteration,omitempty"`
	RequestedAt       time.Time             `json:"requestedAt"`
	Tags              []string              `json:"tags"`
	NodeType          models.NodeType       `json:"nodeType,omitempty"`
	ShareLink         *GateShareInboxStatus `json:"shareLink,omitempty"`
}

func gateInboxItem(g models.Gate, meta runInboxMeta) GateInboxItem {
	var nodeType models.NodeType
	if n := meta.Graph.FindNode(g.NodeID); n != nil {
		nodeType = n.Type
	}
	return GateInboxItem{
		Type: models.InboxItemTypeGate, NodeType: nodeType, RunID: g.RunID, NodeID: g.NodeID, Iteration: g.Iteration,
		WorkflowID: g.WorkflowID, WorkflowName: g.WorkflowName, RunTitle: meta.Title,
		Title: g.Title, BodyMd: g.BodyMd, Actions: g.Actions, Form: g.Form,
		UpstreamNodeID: g.UpstreamNodeID, UpstreamIteration: g.UpstreamIteration,
		RequestedAt: g.RequestedAt, Tags: append([]string{}, meta.Tags...),
	}
}

// ClarifyInboxItem is a pending clarify dialogue or post-run review in the
// unified inbox. Type is the inbox channel (always "clarify" for this path);
// Kind is the list-badge semantic: "clarify" (clarify Agent) or "review"
// (auto Agent with review on).
type ClarifyInboxItem struct {
	Type string                  `json:"type"`
	Kind models.ConversationKind `json:"kind"` // clarify | review
	// State is "starting" while the node's sandbox is still booting (no
	// conversation yet, so no transcript and no reply accepted). "replying"
	// means the item is parked at waiting_human and the review/clarify session
	// is busy (in-flight turn or waiting>0, same as sessionBusy). Empty means
	// parked and idle. starting takes priority over replying.
	State        models.InboxConversationState `json:"state,omitempty"`
	RunID        string                        `json:"runId"`
	NodeID       string                        `json:"nodeId"`
	Iteration    int                           `json:"iteration"`
	WorkflowID   string                        `json:"workflowId"`
	WorkflowName string                        `json:"workflowName"`
	RunTitle     string                        `json:"runTitle,omitempty"`
	Label        string                        `json:"label"`
	Done         bool                          `json:"done"`
	// Takeover marks a user-interrupted auto node (Kind is review).
	Takeover    bool                  `json:"takeover,omitempty"`
	RequestedAt time.Time             `json:"requestedAt"`
	UpdatedAt   time.Time             `json:"updatedAt"`
	Tags        []string              `json:"tags"`
	ShareLink   *GateShareInboxStatus `json:"shareLink,omitempty"`
}

// IsShareableReviewSession reports whether the node can mint a
// ShareLinkKindReview temp link: any Agent node holding a human conversation
// (clarify dialogue or post-run review).
func IsShareableReviewSession(node *models.Node) bool {
	return sharefacts.IsShareableReviewSession(node)
}

// clarifyInboxKind returns the badge semantic for a waiting_human
// conversation: review for an auto Agent's post-run review, else clarify.
func clarifyInboxKind(node *models.Node) models.ConversationKind {
	if node != nil && node.Caps.ReviewEnabled() {
		return models.ConversationKindReview
	}
	return models.ConversationKindClarify
}

// clarifyInboxKindFor is clarifyInboxKind that also files a user takeover
// (an auto node driven through the review path) under review.
func clarifyInboxKindFor(node *models.Node, conv models.ReactConversation) models.ConversationKind {
	if conv.Takeover {
		return models.ConversationKindReview
	}
	return clarifyInboxKind(node)
}

type inboxEntry struct {
	sortAt time.Time
	item   any
}

// PendingInboxItems merges unresolved gates and pending (non-auto) react
// clarifications on alive runs, sorted newest-first by sortAt. When limit > 0
// the result is sliced to [offset:offset+limit]; total is always the full count.
func (s *RunService) PendingInboxItems(wf string, tags []string, offset, limit int) ([]any, int) {
	entries := s.pendingInboxEntries(wf, tags)
	total := len(entries)
	if limit > 0 {
		end := offset + limit
		if offset > total {
			offset = total
		}
		if end > total {
			end = total
		}
		entries = entries[offset:end]
	}
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = e.item
	}
	return out, total
}

func (s *RunService) pendingInboxEntries(wf string, tags []string) []inboxEntry {
	gates := s.pendingGatesFiltered(wf, tags)
	clarifies := s.pendingClarificationsFiltered(wf, tags)
	clarifies = append(clarifies, s.startingClarifiesFiltered(wf, tags)...)

	runIDs := make([]string, 0, len(gates)+len(clarifies))
	seen := map[string]bool{}
	for _, g := range gates {
		if !seen[g.RunID] {
			seen[g.RunID] = true
			runIDs = append(runIDs, g.RunID)
		}
	}
	for _, c := range clarifies {
		if !seen[c.RunID] {
			seen[c.RunID] = true
			runIDs = append(runIDs, c.RunID)
		}
	}
	runMeta := s.runMetaByIDs(runIDs)

	entries := make([]inboxEntry, 0, len(gates)+len(clarifies))
	for _, g := range gates {
		meta := runMeta[g.RunID]
		entries = append(entries, inboxEntry{sortAt: g.RequestedAt, item: gateInboxItem(g, meta)})
	}
	for _, c := range clarifies {
		meta := runMeta[c.RunID]
		if meta.Title != "" {
			c.RunTitle = meta.Title
		}
		c.Tags = append([]string{}, meta.Tags...)
		entries = append(entries, inboxEntry{sortAt: c.UpdatedAt, item: c})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].sortAt.After(entries[j].sortAt)
	})
	return entries
}

type runInboxMeta struct {
	Title string
	Tags  []string
	Graph models.Graph
}

// runMetaByIDs returns Run.Title/Tags keyed by run id.
func (s *RunService) runMetaByIDs(runIDs []string) map[string]runInboxMeta {
	out := make(map[string]runInboxMeta, len(runIDs))
	if len(runIDs) == 0 {
		return out
	}
	var rows []models.Run
	s.db.Model(&models.Run{}).Where("id IN ?", runIDs).Find(&rows)
	for _, r := range rows {
		out[r.ID] = runInboxMeta{Title: strings.TrimSpace(r.Title), Tags: append([]string{}, r.Tags...), Graph: r.Graph}
	}
	return out
}

func (s *RunService) pendingGatesFiltered(wf string, tags []string) []models.Gate {
	q := pendingGateScope(s.db)
	if wf != "" {
		q = q.Where("runs.workflow_id = ?", wf)
	}
	q = applyRunTagsFilter(q, "runs.tags", tags)
	var gates []models.Gate
	q.Order("gates.requested_at desc").Find(&gates)
	return gates
}

func (s *RunService) pendingClarificationsFiltered(wf string, tags []string) []ClarifyInboxItem {
	return s.filterClarifyByWorkflow(s.pendingClarifications(tags), wf)
}

func (s *RunService) startingClarifiesFiltered(wf string, tags []string) []ClarifyInboxItem {
	return s.filterClarifyByWorkflow(s.startingClarifies(tags), wf)
}

func (s *RunService) filterClarifyByWorkflow(clarifies []ClarifyInboxItem, wf string) []ClarifyInboxItem {
	if wf == "" {
		return clarifies
	}
	out := make([]ClarifyInboxItem, 0, len(clarifies))
	for _, c := range clarifies {
		if c.WorkflowID == wf {
			out = append(out, c)
		}
	}
	return out
}

func (s *RunService) pendingClarifications(tags []string) []ClarifyInboxItem {
	var convs []models.ReactConversation
	s.db.Joins("JOIN runs ON runs.id = react_conversations.run_id").
		Where("react_conversations.done = ? AND runs.status NOT IN ?", false, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("react_conversations.id asc").
		Find(&convs)
	if len(convs) == 0 {
		return nil
	}

	runIDs := make([]string, 0, len(convs))
	seenRun := map[string]bool{}
	for _, c := range convs {
		if !seenRun[c.RunID] {
			seenRun[c.RunID] = true
			runIDs = append(runIDs, c.RunID)
		}
	}

	var runs []models.Run
	s.db.Where("id IN ?", runIDs).Find(&runs)
	runByID := make(map[string]models.Run, len(runs))
	for _, r := range runs {
		runByID[r.ID] = r
	}

	seen := map[string]bool{}
	out := make([]ClarifyInboxItem, 0, len(convs))
	for _, conv := range convs {
		key := fmt.Sprintf("%s:%s:%d", conv.RunID, conv.NodeID, conv.Iteration)
		if seen[key] {
			continue
		}
		seen[key] = true

		run, ok := runByID[conv.RunID]
		if !ok {
			continue
		}
		node := run.Graph.FindNode(conv.NodeID)
		// Review waits have no Gate row. Surface them on the clarify inbox
		// channel with kind=review so Gates Inbox / MCP / badge counts stay
		// aligned with Run review.
		// Only surface clarifications where the node is genuinely waiting for
		// human input — exclude failed sandbox-setup paths (even if a stale
		// conversation row exists from before the fix).
		var sr models.StateRun
		if err := s.db.Where("run_id = ? AND node_id = ? AND iteration = ?", conv.RunID, conv.NodeID, conv.Iteration).
			Order("id desc").First(&sr).Error; err != nil || sr.Status != models.NodeRunStatusWaitingHuman {
			continue
		}

		sortAt := latestMessageAt(conv.Messages, run.StartedAt)
		out = append(out, ClarifyInboxItem{
			Type: string(models.InboxItemTypeClarify), Kind: clarifyInboxKindFor(node, conv),
			RunID: conv.RunID, NodeID: conv.NodeID, Iteration: conv.Iteration,
			WorkflowID: run.WorkflowID, WorkflowName: run.WorkflowName,
			RunTitle: strings.TrimSpace(run.Title),
			Label:    nodeLabel(run.Graph, conv.NodeID), Done: conv.Done, Takeover: conv.Takeover, Tags: append([]string{}, run.Tags...),
			RequestedAt: run.StartedAt, UpdatedAt: sortAt,
		})
	}
	return out
}

// startingClarifies lists clarify Agents whose sandbox is still booting: the
// StateRun row is already "running" (written the moment the FSM enters the node)
// but no conversation exists yet, so pendingClarifications cannot see them. They
// surface as loading cards so an approval appears in the inbox the instant the
// run starts, on any tab and across refreshes.
func (s *RunService) startingClarifies(tags []string) []ClarifyInboxItem {
	var states []models.StateRun
	s.db.Model(&models.StateRun{}).
		Joins("JOIN runs ON runs.id = state_runs.run_id").
		Where("state_runs.node_type = ? AND state_runs.status = ? AND runs.status NOT IN ?",
			models.NodeTypeAgent, models.NodeRunStatusRunning, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("state_runs.id asc").
		Find(&states)
	if len(states) == 0 {
		return nil
	}

	runIDs := make([]string, 0, len(states))
	seenRun := map[string]bool{}
	for _, sr := range states {
		if !seenRun[sr.RunID] {
			seenRun[sr.RunID] = true
			runIDs = append(runIDs, sr.RunID)
		}
	}

	var runs []models.Run
	s.db.Where("id IN ?", runIDs).Find(&runs)
	runByID := make(map[string]models.Run, len(runs))
	for _, r := range runs {
		runByID[r.ID] = r
	}

	var convs []models.ReactConversation
	s.db.Select("run_id", "node_id", "iteration").Where("run_id IN ?", runIDs).Find(&convs)
	hasConv := make(map[string]bool, len(convs))
	for _, c := range convs {
		hasConv[fmt.Sprintf("%s:%s:%d", c.RunID, c.NodeID, c.Iteration)] = true
	}

	out := make([]ClarifyInboxItem, 0, len(states))
	for _, sr := range states {
		key := fmt.Sprintf("%s:%s:%d", sr.RunID, sr.NodeID, sr.Iteration)
		if hasConv[key] {
			continue
		}
		run, ok := runByID[sr.RunID]
		if !ok || !run.Graph.FindNode(sr.NodeID).Caps.Clarify() {
			continue
		}
		startedAt := run.StartedAt
		if sr.StartedAt != nil {
			startedAt = *sr.StartedAt
		}
		out = append(out, ClarifyInboxItem{
			Type: string(models.InboxItemTypeClarify), Kind: models.ConversationKindClarify, State: models.InboxConversationStateStarting,
			RunID: sr.RunID, NodeID: sr.NodeID, Iteration: sr.Iteration,
			WorkflowID: run.WorkflowID, WorkflowName: run.WorkflowName,
			RunTitle: strings.TrimSpace(run.Title),
			Label:    nodeLabel(run.Graph, sr.NodeID), Tags: append([]string{}, run.Tags...),
			RequestedAt: startedAt, UpdatedAt: startedAt,
		})
	}
	return out
}

// ReviewSessionBusy reports whether a parked review/clarify session is busy
// (sessionBusy: in-flight turn or queue waiting > 0).
type ReviewSessionBusy func(runID, nodeID string) bool

// AttachInboxReplyingState writes state=replying onto parked clarify items whose
// review session is busy. starting is left untouched (higher priority). Human
// gates are ignored. Items stay in the slice — busy never unlists them.
func AttachInboxReplyingState(items []any, busy ReviewSessionBusy) {
	if busy == nil || len(items) == 0 {
		return
	}
	for i, it := range items {
		c, ok := it.(ClarifyInboxItem)
		if !ok {
			continue
		}
		if c.State == models.InboxConversationStateStarting {
			continue
		}
		if busy(c.RunID, c.NodeID) {
			c.State = models.InboxConversationStateReplying
			items[i] = c
			continue
		}
		if c.State == models.InboxConversationStateReplying {
			c.State = models.InboxConversationStateUnset
			items[i] = c
		}
	}
}
