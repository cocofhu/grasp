package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
)

// NodeOutcomeArtifactName is the optional audit artifact written on node_complete.
const NodeOutcomeArtifactName = "node_complete.json"

// OutcomeStatus is the agent-reported completion status.
const (
	OutcomeSuccess = "success"
	OutcomeFailed  = "failed"
)

// OutcomeCheck is an optional agent self-attestation entry (platform does not
// interpret business semantics).
type OutcomeCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

// NodeOutcome is the agent-reported completion mark for the active node.
type NodeOutcome struct {
	Status  string         `json:"status"`
	Summary string         `json:"summary,omitempty"`
	Error   string         `json:"error,omitempty"`
	Outputs map[string]any `json:"outputs,omitempty"`
	Checks  []OutcomeCheck `json:"checks,omitempty"`
	// Handoff is the brief for the downstream node(s); required by
	// node_complete when the active node has a downstream.
	Handoff string `json:"handoff,omitempty"`
}

// OutcomeValidateIn is the input to OutcomeValidator.
type OutcomeValidateIn struct {
	RunID    string
	NodeID   string
	NodeType string
	Outcome  NodeOutcome
	// Language is the node's; a rejection message renders in it.
	Language lang.Tag
}

// OutcomeValidateOut is the validator result.
type OutcomeValidateOut struct {
	Accept       bool
	Message      string
	OutputsPatch map[string]any
}

// OutcomeValidator validates a reported (or engine-finalized) node outcome.
// Default checks always run first; RPC validators are chained after Default
// via ChainedOutcomeValidator and must not replace Default.
type OutcomeValidator interface {
	Validate(ctx context.Context, in OutcomeValidateIn) (OutcomeValidateOut, error)
}

// DefaultOutcomeValidator validates the node_complete payload shape.
// It does not run git/glab (submit_mr verifyMR) or business RPC.
// Product existence and quality gates remain engine DefaultChecks.
type DefaultOutcomeValidator struct{}

func (DefaultOutcomeValidator) Validate(_ context.Context, in OutcomeValidateIn) (OutcomeValidateOut, error) {
	st := strings.TrimSpace(strings.ToLower(in.Outcome.Status))
	if st != OutcomeSuccess && st != OutcomeFailed {
		return OutcomeValidateOut{
			Accept:  false,
			Message: prompts.Text(in.Language, prompts.McpOutcomeStatusInvalid, nil),
		}, nil
	}
	return OutcomeValidateOut{Accept: true}, nil
}

// ChainedOutcomeValidator runs Default first; only on Accept does it call RPC.
// RPC may be nil (no business validator configured).
type ChainedOutcomeValidator struct {
	Default OutcomeValidator // required
	RPC     OutcomeValidator // optional
}

func (c ChainedOutcomeValidator) Validate(ctx context.Context, in OutcomeValidateIn) (OutcomeValidateOut, error) {
	if c.Default == nil {
		return OutcomeValidateOut{Accept: false, Message: "default outcome validator missing"}, nil
	}
	out, err := c.Default.Validate(ctx, in)
	if err != nil || !out.Accept {
		return out, err
	}
	if c.RPC == nil {
		return out, nil
	}
	rpcOut, rpcErr := c.RPC.Validate(ctx, in)
	if rpcErr != nil || !rpcOut.Accept {
		return rpcOut, rpcErr
	}
	// Merge patches: Default first, RPC overrides.
	if len(out.OutputsPatch) > 0 || len(rpcOut.OutputsPatch) > 0 {
		merged := map[string]any{}
		for k, v := range out.OutputsPatch {
			merged[k] = v
		}
		for k, v := range rpcOut.OutputsPatch {
			merged[k] = v
		}
		rpcOut.OutputsPatch = merged
	}
	if rpcOut.Message == "" {
		rpcOut.Message = out.Message
	}
	return rpcOut, nil
}

// SetOutcomeValidator wires the chained validator used by node_complete and
// engine post-default RPC. Nil resets to Default-only.
func (h *Host) SetOutcomeValidator(v OutcomeValidator) {
	h.mu.Lock()
	h.outcomeValidator = v
	h.mu.Unlock()
}

// outcomeValidatorOrDefault returns the configured validator or Default-only chain.
func (h *Host) outcomeValidatorOrDefault() OutcomeValidator {
	h.mu.RLock()
	v := h.outcomeValidator
	h.mu.RUnlock()
	if v != nil {
		return v
	}
	return ChainedOutcomeValidator{Default: DefaultOutcomeValidator{}}
}

// SetRPCOutcomeValidator installs RPC as the second stage after Default.
// Passing nil clears RPC (Default-only).
func (h *Host) SetRPCOutcomeValidator(rpc OutcomeValidator) {
	h.SetOutcomeValidator(ChainedOutcomeValidator{
		Default: DefaultOutcomeValidator{},
		RPC:     rpc,
	})
}

// PeekOutcome returns the buffered outcome for (runID, nodeID) without clearing.
func (h *Host) PeekOutcome(runID, nodeID string) (NodeOutcome, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	byNode := h.outcomes[runID]
	if byNode == nil {
		return NodeOutcome{}, false
	}
	o, ok := byNode[nodeID]
	return o, ok
}

// TakeOutcome returns and clears the buffered outcome for (runID, nodeID).
func (h *Host) TakeOutcome(runID, nodeID string) (NodeOutcome, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	byNode := h.outcomes[runID]
	if byNode == nil {
		return NodeOutcome{}, false
	}
	o, ok := byNode[nodeID]
	if ok {
		delete(byNode, nodeID)
	}
	return o, ok
}

// ClearOutcome drops any buffered node_complete mark for (runID, nodeID).
// Call only at a new attempt / new iteration (or equivalent fresh node visit)
// so a mark from a failed/retried turn cannot satisfy ensureOutcome or
// TakeOutcome later. Same-visit react multi-round replies must NOT call this.
// Best-effort: also deletes the audit node_complete.json so artifact adoption
// cannot revive a stale mark across attempts.
func (h *Host) ClearOutcome(runID, nodeID string) {
	h.mu.Lock()
	var (
		o  NodeOutcome
		ok bool
	)
	if byNode := h.outcomes[runID]; byNode != nil {
		o, ok = byNode[nodeID]
		if ok {
			delete(byNode, nodeID)
		}
	}
	delete(h.markSeq, runID+"|"+nodeID)
	h.mu.Unlock()
	if ok {
		log.Info().Str("run_id", runID).Str("node_id", nodeID).
			Str("status", o.Status).Str("summary", o.Summary).
			Msg("cleared stale node_complete mark before new attempt")
	}
	h.clearOutcomeArtifact(runID)
}

// SetOutcomeAllowed controls whether a clarify Agent may see/call
// node_complete for this run. Flipping the flag bumps ToolsListGeneration and
// notifies HTTP MCP sessions. Auto Agents ignore the flag and always expose it.
func (h *Host) SetOutcomeAllowed(runID string, allowed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	prev := h.outcomeAllowed[runID]
	if prev == allowed {
		return
	}
	h.outcomeAllowed[runID] = allowed
	h.toolsListGen[runID]++
	h.notifyToolSessionsLocked(runID)
	log.Info().Str("run_id", runID).Bool("allowed", allowed).
		Int("tools_list_gen", h.toolsListGen[runID]).
		Msg("clarify outcome tool surface refreshed")
}

// SetOutcomePermissionSource wires the durable permission for session runs.
func (h *Host) SetOutcomePermissionSource(source func(runID string) (allowed, owned bool)) {
	h.mu.Lock()
	h.outcomeSource = source
	h.mu.Unlock()
}

// OutcomeAllowed reports whether the human confirm has opened the outcome tool
// for this run's clarify dialogue. Defaults to false.
func (h *Host) OutcomeAllowed(runID string) bool {
	if allowed, owned := h.receiptOutcomePermission(runID); owned {
		return allowed
	}
	return h.outcomeAllowedInMemory(runID)
}

func (h *Host) receiptOutcomePermission(runID string) (bool, bool) {
	h.mu.RLock()
	source := h.outcomeSource
	h.mu.RUnlock()
	if source == nil {
		return false, false
	}
	return source(runID)
}

func (h *Host) outcomeAllowedInMemory(runID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.outcomeAllowed[runID]
}

// ToolsListGeneration is a monotonic counter bumped when the clarify outcome
// tool surface changes. HTTP SSE streams use it to recover missed invalidations;
// the counter itself is not a client notification.
func (h *Host) ToolsListGeneration(runID string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.toolsListGen[runID]
}

// hideNodeComplete reports whether tools/list and tools/call must treat
// node_complete as absent for this run (clarify dialogue before confirm).
func (h *Host) hideNodeComplete(runID string) bool {
	if allowed, owned := h.receiptOutcomePermission(runID); owned {
		return !allowed
	}
	if !h.ActiveCaps(runID).Clarify() {
		return false
	}
	return !h.outcomeAllowedInMemory(runID)
}

// listedTools returns the MCP tools/list payload: only the tools the active
// Agent may call, and no node_complete before a clarify dialogue is confirmed.
func (h *Host) listedTools(runID string) []map[string]any {
	caps := h.ActiveCaps(runID)
	solo := strings.HasPrefix(runID, models.SoloArtifactRunPrefix)
	hideOutcome := h.hideNodeComplete(runID)
	l := h.ActiveLanguage(runID)
	var out []map[string]any
	for _, tool := range h.tools.Group(toolapi.Base) {
		name := string(tool.Name)
		if (solo && tool.WorkflowOnly) || (name == string(toolNameNodeComplete) && hideOutcome) || !toolListed(caps, name) {
			continue
		}
		out = append(out, tool.Describe(l))
	}
	h.mu.RLock()
	hasConversationHistory := h.conversationHistory != nil
	hasFiles := h.artifactFiles != nil
	h.mu.RUnlock()
	if hasFiles {
		out = append(out, h.tools.DescribeGroup(toolapi.Files, l)...)
	}
	if hasConversationHistory {
		node := h.ActiveNode(runID)
		if solo && node == models.SoloNodeID {
			out = append(out, h.tools.Describe(toolapi.ToolName(toolNameGetHistory), l))
		}
		// Listed for every Solo run and workflow node: CLIs rarely refetch
		// tools/list, and the first @ may arrive turns after the CLI started.
		// Workflow reads are limited to references pinned on the same run.
		if h.referenceReader() != nil && node != "" && node != syntheticScopeNodeMCP {
			out = append(out, h.tools.Describe(toolapi.ToolName(toolNameReadReference), l))
		}
	}
	if !solo && h.pageToolsListed(runID) {
		out = append(out, h.tools.DescribeGroup(toolapi.Pages, l)...)
	}
	if !solo && h.liveToolListed(runID) {
		out = append(out, h.tools.DescribeGroup(toolapi.Live, l)...)
	}
	return out
}

// clearOutcomeArtifact drops the audit node_complete.json when the store
// supports deletion (production ArtifactService). No-op for stores that do not.
func (h *Host) clearOutcomeArtifact(runID string) {
	if h == nil || h.store == nil || runID == "" {
		return
	}
	d, ok := h.store.(ArtifactDeleter)
	if !ok {
		return
	}
	if err := d.Delete(runID, NodeOutcomeArtifactName); err != nil {
		log.Warn().Err(err).Str("run_id", runID).
			Msg("clear node_complete.json before new attempt failed")
	}
}

// PeekOutcomeArtifact reads and classifies the audit node_complete.json for a
// run without authorizing a token (engine / ensure paths). Missing → absent.
func (h *Host) PeekOutcomeArtifact(runID string) (NodeOutcome, OutcomeArtifactState) {
	if h == nil || h.store == nil || runID == "" {
		return NodeOutcome{}, OutcomeArtifactAbsent
	}
	content, ok := h.store.Get(runID, NodeOutcomeArtifactName)
	if !ok {
		return NodeOutcome{}, OutcomeArtifactAbsent
	}
	return ClassifyOutcomeArtifact(content)
}

// RestoreOutcomeFromArtifact adopts a parseable node_complete.json into the
// Host outcome buffer when memory mark is missing. Returns true when restored.
func (h *Host) RestoreOutcomeFromArtifact(runID, nodeID string) bool {
	o, state := h.PeekOutcomeArtifact(runID)
	if state != OutcomeArtifactAdoptable {
		return false
	}
	if nodeID == "" {
		nodeID = h.ActiveNode(runID)
	}
	if nodeID == "" || nodeID == syntheticScopeNodeMCP {
		return false
	}
	h.storeOutcome(runID, nodeID, o)
	log.Info().Str("run_id", runID).Str("node_id", nodeID).
		Str("status", o.Status).
		Msg("restored node_complete mark from artifact")
	return true
}

// OutcomeArtifactState classifies node_complete.json for CAPA A7 evidence.
type OutcomeArtifactState int

const (
	OutcomeArtifactAbsent OutcomeArtifactState = iota
	OutcomeArtifactAdoptable
	OutcomeArtifactCorrupt
)

// ClassifyOutcomeArtifact parses audit JSON. Only status success|failed is adoptable.
func ClassifyOutcomeArtifact(content string) (NodeOutcome, OutcomeArtifactState) {
	content = strings.TrimSpace(content)
	if content == "" {
		return NodeOutcome{}, OutcomeArtifactAbsent
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(content), &raw); err != nil {
		return NodeOutcome{}, OutcomeArtifactCorrupt
	}
	o, err := ParseNodeOutcome(raw)
	if err != nil {
		return NodeOutcome{}, OutcomeArtifactCorrupt
	}
	return o, OutcomeArtifactAdoptable
}

// HasOutcome reports whether a non-cleared outcome exists for the node.
func (h *Host) HasOutcome(runID, nodeID string) bool {
	_, ok := h.PeekOutcome(runID, nodeID)
	return ok
}

// storeOutcome locks and writes the outcome buffer (last write wins).
func (h *Host) storeOutcome(runID, nodeID string, o NodeOutcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.outcomes[runID] == nil {
		h.outcomes[runID] = map[string]NodeOutcome{}
	}
	h.outcomes[runID][nodeID] = o
	if h.markSeq == nil {
		h.markSeq = map[string]uint64{}
	}
	h.seq++
	h.markSeq[runID+"|"+nodeID] = h.seq
}

// NoteNodeChange records that nodeID changed its products or code, so any
// node_complete mark buffered before now is stale (see OutcomeCurrent).
func (h *Host) NoteNodeChange(runID, nodeID string) {
	if h == nil || runID == "" || nodeID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.changeSeq == nil {
		h.changeSeq = map[string]uint64{}
	}
	h.seq++
	h.changeSeq[runID+"|"+nodeID] = h.seq
}

// OutcomeCurrent reports whether the node called node_complete in this visit
// and no product or code change was noted after it. A mark the engine already
// took still counts; ClearOutcome forgets it.
func (h *Host) OutcomeCurrent(runID, nodeID string) bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	key := runID + "|" + nodeID
	mark := h.markSeq[key]
	return mark > 0 && mark > h.changeSeq[key]
}

// ValidateOutcome runs the chained validator (Default then optional RPC).
func (h *Host) ValidateOutcome(ctx context.Context, in OutcomeValidateIn) (OutcomeValidateOut, error) {
	return h.outcomeValidatorOrDefault().Validate(ctx, in)
}

// ParseNodeOutcome builds a NodeOutcome from MCP tool arguments.
func ParseNodeOutcome(args map[string]any) (NodeOutcome, error) {
	st := strings.TrimSpace(strings.ToLower(asString(args["status"])))
	if st != OutcomeSuccess && st != OutcomeFailed {
		return NodeOutcome{}, prompts.NewError(prompts.McpStatusInvalid, nil)
	}
	o := NodeOutcome{
		Status:  st,
		Summary: strings.TrimSpace(asString(args["summary"])),
		Error:   strings.TrimSpace(asString(args["error"])),
		Handoff: strings.TrimSpace(asString(args["handoff"])),
	}
	if raw, ok := args["outputs"].(map[string]any); ok && len(raw) > 0 {
		o.Outputs = raw
	}
	if checks := parseOutcomeChecks(args["checks"]); len(checks) > 0 {
		o.Checks = checks
	}
	return o, nil
}

func parseOutcomeChecks(v any) []OutcomeCheck {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]OutcomeCheck, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(asString(m["name"]))
		if name == "" {
			continue
		}
		out = append(out, OutcomeCheck{
			Name:   name,
			Passed: asBool(m["passed"]),
			Detail: strings.TrimSpace(asString(m["detail"])),
		})
	}
	return out
}

// MergeOutcomeOutputs copies outcome.outputs into dst (creating dst if nil).
func MergeOutcomeOutputs(dst map[string]any, o NodeOutcome) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range o.Outputs {
		dst[k] = v
	}
	if o.Summary != "" {
		dst["outcome_summary"] = o.Summary
	}
	if o.Status != "" {
		dst["outcome_status"] = o.Status
	}
	if o.Handoff != "" {
		dst[models.OutputHandoff] = o.Handoff
		dst[models.OutputHandoffSource] = string(models.HandoffSourceAgent)
	}
	return dst
}

// ActiveDownstream returns the handoff consumers of (runID, nodeID), resolved
// from the run graph on every call so a restart or another replica enforces
// the same handoff contract. Nil means no handoff is required.
func (h *Host) ActiveDownstream(runID, nodeID string) []models.HandoffTarget {
	h.mu.RLock()
	src := h.downstreamSrc
	h.mu.RUnlock()
	if src == nil {
		return nil
	}
	return src(runID, nodeID)
}

// validateHandoff enforces the handoff contract for a node with downstream.
func validateHandoff(o NodeOutcome, targets []models.HandoffTarget) error {
	if len(targets) == 0 {
		return nil
	}
	if o.Handoff == "" {
		return prompts.NewError(prompts.McpHandoffMissing, prompts.Args{"Targets": models.HandoffTargets(targets)})
	}
	if n := len([]rune(o.Handoff)); n > models.HandoffMaxRunes {
		return prompts.NewError(prompts.McpHandoffTooLong, prompts.Args{"Runes": n, "Max": models.HandoffMaxRunes})
	}
	return nil
}

// OutcomeJSON returns a stable JSON encoding for audit artifacts.
func OutcomeJSON(o NodeOutcome) string {
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}
