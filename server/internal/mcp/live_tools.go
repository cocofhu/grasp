package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

const liveUpdateTool = "live_update"

// LiveReport is one live_update call from the agent.
type LiveReport struct {
	SID      string
	State    models.LiveState
	File     string
	Variants []models.LiveVariant
	Error    string
	Variant  int // optional explicit ordinal for a Chat begin
}

// LiveUpdater records Live variant progress reported by the agent.
type LiveUpdater interface {
	LiveEnabled(runID, nodeID string) bool
	ApplyLiveReport(runID, nodeID string, r LiveReport) (*models.LiveSession, error)
}

// SetLiveUpdater wires the live_update tool.
func (h *Host) SetLiveUpdater(u LiveUpdater) {
	h.mu.Lock()
	h.liveUpdater = u
	h.mu.Unlock()
}

func (h *Host) liveUpdaterFor(runID string) (LiveUpdater, string, bool) {
	h.mu.RLock()
	u := h.liveUpdater
	h.mu.RUnlock()
	if u == nil || !models.LiveNodeSupported(h.ActiveCaps(runID)) {
		return nil, "", false
	}
	nodeID := h.ActiveNode(runID)
	if nodeID == "" || !u.LiveEnabled(runID, nodeID) {
		return nil, "", false
	}
	return u, nodeID, true
}

// liveToolListed reports whether tools/list should carry live_update.
func (h *Host) liveToolListed(runID string) bool {
	_, _, ok := h.liveUpdaterFor(runID)
	return ok
}

func (h *Host) runLiveUpdate(runID, token string, args map[string]any) (string, bool) {
	if !h.authorize(runID, token) {
		return liveUpdateTool + " failed: " + h.message(runID, ErrUnauthorized), true
	}
	u, nodeID, ok := h.liveUpdaterFor(runID)
	if !ok {
		return h.text(runID, prompts.McpLiveUnavailable, prompts.Args{"Tool": liveUpdateTool}), true
	}
	if h.ActiveCaps(runID).ReviewEnabled() && !h.InReviewPhase(runID) {
		return h.text(runID, prompts.McpLiveReviewOnly, prompts.Args{"Tool": liveUpdateTool}), true
	}
	r, err := parseLiveReport(args)
	if err != nil {
		return liveUpdateTool + " failed: " + h.message(runID, err), true
	}
	sess, err := u.ApplyLiveReport(runID, nodeID, r)
	if err != nil {
		return liveUpdateTool + " failed: " + h.message(runID, err), true
	}
	return formatLiveReportResult(h.ActiveLanguage(runID), sess), false
}

func parseLiveReport(args map[string]any) (LiveReport, error) {
	r := LiveReport{
		SID:   strings.TrimSpace(asString(args["session_id"])),
		State: models.LiveState(strings.TrimSpace(asString(args["state"]))),
		File:  strings.TrimSpace(asString(args["file"])),
		Error: strings.TrimSpace(asString(args["error"])),
	}
	if r.SID == "" {
		return r, fmt.Errorf("'session_id' is required")
	}
	if r.State == models.LiveStateUnset {
		return r, fmt.Errorf("'state' is required")
	}
	if v, ok := args["variant"]; ok {
		n, numeric := v.(float64)
		if !numeric || n != math.Trunc(n) || n < 1 || n > models.LiveMaxTotal {
			return r, prompts.NewError(prompts.McpLiveVariantInvalid, nil)
		}
		r.Variant = int(n)
	}
	raw, present := args["variants"]
	if !present || raw == nil {
		return r, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return r, prompts.NewError(prompts.McpLiveVariantsNotArray, nil)
	}
	r.Variants = make([]models.LiveVariant, 0, len(list))
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			return r, prompts.NewError(prompts.McpLiveVariantItemInvalid, nil)
		}
		r.Variants = append(r.Variants, models.LiveVariant{N: asInt(m["n"]), Label: asString(m["label"])})
	}
	return r, nil
}

func formatLiveReportResult(l lang.Tag, s *models.LiveSession) string {
	if s == nil {
		return "ok"
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.McpLiveOk, prompts.Args{"ID": s.ID, "State": s.State}))
	if len(s.Variants) > 0 && s.State == models.LiveStateReady {
		b.WriteString(prompts.Text(l, prompts.McpLiveVariants, prompts.Args{"Count": len(s.Variants)}))
	}
	switch s.State {
	case models.LiveStateAccepting:
		b.WriteString(prompts.Text(l, prompts.McpLiveAccepting, prompts.Args{"N": s.Selected}))
		params, _ := json.Marshal(s.FinalParams)
		b.Write(params)
		b.WriteString(prompts.Text(l, prompts.McpLiveAcceptingNext, nil))
	case models.LiveStateRefining:
		b.WriteString(prompts.Text(l, prompts.McpLiveRefining, prompts.Args{"N": s.Selected}))
	case models.LiveStateReady:
		b.WriteString(prompts.Text(l, prompts.McpLiveReady, nil))
	case models.LiveStateAccepted, models.LiveStateDiscarded:
		b.WriteString(prompts.Text(l, prompts.McpLiveEnded, nil))
	} //exhaustive:ignore Only states with dedicated report text add a suffix.
	return b.String()
}

func liveTools(l lang.Tag) []map[string]any {
	d := func(k prompts.Key) string { return prompts.Text(l, k, nil) }
	return []map[string]any{{
		"name":        liveUpdateTool,
		"description": d(prompts.ToolSpecLiveUpdate),
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"session_id": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateSessionID)},
				"state": map[string]any{"type": "string", "enum": []string{
					string(models.LiveStateRefining), string(models.LiveStateAccepting), string(models.LiveStateReady), string(models.LiveStateFailed),
					string(models.LiveStateAccepted), string(models.LiveStateDiscarded), string(models.LiveStateDone),
				}},
				"file":    map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateFile)},
				"variant": map[string]any{"type": "integer", "description": d(prompts.ToolSpecLiveUpdateVariant)},
				"variants": map[string]any{
					"type":        "array",
					"description": d(prompts.ToolSpecLiveUpdateVariants),
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"n":     map[string]any{"type": "integer", "description": d(prompts.ToolSpecLiveUpdateVariantsItemN)},
							"label": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateVariantsItemLabel)},
						},
						"required": []string{"n"},
					},
				},
				"error": map[string]any{"type": "string", "description": d(prompts.ToolSpecLiveUpdateError)},
			},
			"required": []string{"session_id", "state"},
		},
	}}
}
