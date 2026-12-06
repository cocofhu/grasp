package engine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/prompts"
)

var (
	nodeOutRefRE  = regexp.MustCompile(`^\{\{nodes\.([^.]+)\.outputs\.([^}]+)\}\}$`)
	artifactRefRE = regexp.MustCompile(`^\{\{artifact\("([^"]+)"\)\}\}$`)
)

const (
	cardStatusOK     = "ok"
	cardStatusFailed = "failed"
)

type outputSourceRef struct {
	kind      string // node | artifact | unknown
	nodeID    string
	outputKey string
	artifact  string
	raw       string
}

func parseOutputSourceRef(tmpl string) outputSourceRef {
	t := strings.TrimSpace(tmpl)
	if m := nodeOutRefRE.FindStringSubmatch(t); len(m) == 3 {
		return outputSourceRef{kind: "node", nodeID: m[1], outputKey: m[2], raw: t}
	}
	if m := artifactRefRE.FindStringSubmatch(t); len(m) == 2 {
		return outputSourceRef{kind: "artifact", artifact: m[1], raw: t}
	}
	return outputSourceRef{kind: "unknown", raw: t}
}

func resolveOutputResults(cfg map[string]any) []string {
	raw, _ := cfg["results"].([]any)
	var out []string
	for _, item := range raw {
		if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (e *Engine) nodeLatestStatus(c *execCtx, nodeID string) models.NodeRunStatus {
	var sr models.StateRun
	err := e.db.Where("run_id = ? AND node_id = ?", c.run.ID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error
	if err != nil {
		return models.NodeRunStatusUnknown
	}
	return sr.Status
}

func structuredArtifactForKey(key string) string {
	m := nodereg.BuildManifest()
	if name, ok := m.OutputKeyToArtifact[key]; ok {
		return name
	}
	return ""
}

// outputKeyTitles names the cards of well-known node outputs.
var outputKeyTitles = map[string]prompts.Key{
	"plan":                  prompts.OutputTitlePlan,
	"clarified_requirement": prompts.OutputTitleClarifiedRequirement,
	"research":              prompts.OutputTitleResearch,
	"test_result":           prompts.OutputTitleTestResult,
	"review":                prompts.OutputTitleReview,
	"implementation_result": prompts.OutputTitleImplementationResult,
	"merge_request":         prompts.OutputTitleMergeRequest,
	"page":                  prompts.OutputTitlePage,
	"content":               prompts.OutputTitleContent,
}

func cardTitleForNodeRef(l lang.Tag, c *execCtx, ref outputSourceRef) string {
	label := eNodeLabel(c, ref.nodeID)
	if key, ok := outputKeyTitles[ref.outputKey]; ok {
		return prompts.Text(l, key, prompts.Args{"Label": label})
	}
	return label + " · " + ref.outputKey
}

func eNodeLabel(c *execCtx, nodeID string) string {
	for _, n := range c.graph.Nodes {
		if n.ID == nodeID {
			if lbl := strings.TrimSpace(n.Label); lbl != "" {
				return lbl
			}
		}
	}
	return nodeID
}

// visualNodePageName is the per-source physical copy of page.html so two visual
// nodes in one run stay independently addressable. The logical alias page.html
// is unchanged (Agent write_artifact + gate / single-visual fallback).
func visualNodePageName(nodeID string) string {
	return nodeID + "." + mcp.PageArtifactName
}

// Output card kinds. Cards saved before these ids carry Chinese labels,
// which the web client maps to them.
const (
	cardKindStructured = "structured"
	cardKindCustom     = "custom"
	cardKindMarkdown   = "markdown"
	cardKindFailed     = "failed"
)

func markFailCard(l lang.Tag, card map[string]any, failTitle, reason prompts.Key, args prompts.Args) map[string]any {
	card["typeTag"] = cardKindFailed
	card["status"] = cardStatusFailed
	card["failTitle"] = prompts.Text(l, failTitle, nil)
	card["errorReason"] = prompts.Text(l, reason, args)
	return card
}

func hasDisplayableNodeOutput(outs map[string]any, key string) bool {
	if outs == nil {
		return false
	}
	val, ok := outs[key]
	if !ok {
		return false
	}
	if strings.TrimSpace(models.VarDisplayText(val)) != "" {
		return true
	}
	if artName := structuredArtifactForKey(key); artName != "" && key != "page" {
		m := nodereg.BuildManifest()
		if jsonKey, mapped := m.ArtifactToOutputJSON[artName]; mapped {
			if snap, exists := outs[jsonKey]; exists {
				if s, isStr := snap.(string); isStr && strings.TrimSpace(s) != "" {
					return true
				}
			}
		}
	}
	return false
}

// buildOutputCard returns the card and whether execOutput should append it.
// Unexecuted (no StateRun), skipped, and non-terminal sources with nothing to
// show are hidden — they must not become failed cards.
func (e *Engine) buildOutputCard(c *execCtx, idx int, tmpl string) (map[string]any, bool) {
	l := c.graph.AgreedLanguage()
	ref := parseOutputSourceRef(tmpl)
	card := map[string]any{
		"index":    idx,
		"template": tmpl,
		"status":   cardStatusOK,
	}

	switch ref.kind {
	case "node":
		card["nodeId"] = ref.nodeID
		card["outputKey"] = ref.outputKey
		card["title"] = cardTitleForNodeRef(l, c, ref)
		st := e.nodeLatestStatus(c, ref.nodeID)
		outs := c.nodeOutputs[ref.nodeID]
		if st == models.NodeRunStatusUnknown || st == models.NodeRunStatusSkipped {
			return nil, false
		}
		if st.IsActive() && !hasDisplayableNodeOutput(outs, ref.outputKey) {
			return nil, false
		}
		if st == models.NodeRunStatusFailed {
			return markFailCard(l, card, prompts.OutputFailSourceFailed, prompts.OutputReasonUpstreamStatus, prompts.Args{"Status": st}), true
		}
		if st == models.NodeRunStatusCancelled {
			return markFailCard(l, card, prompts.OutputFailSourceCancelled, prompts.OutputReasonUpstreamStatus, prompts.Args{"Status": st}), true
		}
		if outs == nil {
			return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonNoOutput, nil), true
		}
		val, ok := outs[ref.outputKey]
		if !ok {
			return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonKeyMissing, prompts.Args{"Key": ref.outputKey}), true
		}
		// page→page.html is in OutputKeyToArtifact for artifact naming, but it is a
		// custom HTML product (no *_json). Exclude it so the dedicated branch below
		// is reachable and ends up as a custom card with artifactName={nodeId}.page.html.
		if artName := structuredArtifactForKey(ref.outputKey); artName != "" && ref.outputKey != "page" {
			card["typeTag"] = cardKindStructured
			card["structuredArtifactName"] = artName
			m := nodereg.BuildManifest()
			if jsonKey, ok := m.ArtifactToOutputJSON[artName]; ok {
				if snap, ok := outs[jsonKey]; ok {
					if s, ok := snap.(string); ok && strings.TrimSpace(s) != "" {
						card["jsonSnapshot"] = s
					} else if b, err := json.Marshal(snap); err == nil {
						card["jsonSnapshot"] = string(b)
					}
				}
			}
			if md, ok := val.(string); ok && strings.TrimSpace(md) != "" {
				card["markdown"] = md
			}
			if card["jsonSnapshot"] == nil && (card["markdown"] == nil || card["markdown"] == "") {
				return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonStructuredEmpty, nil), true
			}
			return card, true
		}
		if ref.outputKey == "content" || ref.outputKey == "page" {
			md := models.VarDisplayText(val)
			if strings.TrimSpace(md) == "" {
				return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonNoOutput, nil), true
			}
			if ref.outputKey == "page" {
				card["typeTag"] = cardKindCustom
				card["artifactName"] = visualNodePageName(ref.nodeID)
				card["markdown"] = md
			} else {
				card["typeTag"] = cardKindMarkdown
				card["markdown"] = md
			}
			return card, true
		}
		md := models.VarDisplayText(val)
		if strings.TrimSpace(md) == "" {
			return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonNoOutput, nil), true
		}
		card["typeTag"] = cardKindMarkdown
		card["markdown"] = md
		return card, true

	case "artifact":
		card["title"] = prompts.Text(l, prompts.OutputTitleArtifact, prompts.Args{"Name": ref.artifact})
		card["artifactName"] = ref.artifact
		content, ok := e.store.Get(c.run.ID, ref.artifact)
		if !ok || strings.TrimSpace(content) == "" {
			return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonArtifactMissing, prompts.Args{"Name": ref.artifact}), true
		}
		if isKnownStructuredArtifact(ref.artifact) {
			card["typeTag"] = cardKindStructured
			card["structuredArtifactName"] = ref.artifact
			card["jsonSnapshot"] = content
			return card, true
		}
		card["typeTag"] = cardKindCustom
		return card, true

	default:
		card["title"] = prompts.Text(l, prompts.OutputTitleCustom, prompts.Args{"Template": tmpl})
		return markFailCard(l, card, prompts.OutputFailMissing, prompts.OutputReasonBadTemplate, nil), true
	}
}

func isKnownStructuredArtifact(name string) bool {
	m := nodereg.BuildManifest()
	_, ok := m.ArtifactToOutputJSON[name]
	return ok
}

func (e *Engine) execOutput(c *execCtx, node *models.Node) nodeOutcome {
	templates := resolveOutputResults(node.Config)
	cards := make([]map[string]any, 0, len(templates))
	for _, tmpl := range templates {
		card, include := e.buildOutputCard(c, len(cards)+1, tmpl)
		if !include {
			continue
		}
		cards = append(cards, card)
	}
	outputs := map[string]any{
		"outputCards": cards,
		"results":     templates,
	}
	return nodeOutcome{status: models.NodeRunStatusCompleted, outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.OutputComplete, nil), outputs: outputs}
}
