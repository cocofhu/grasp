package api

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/repository"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

// Prompt describes the immutable inputs to an Agent's first turn.
type Prompt struct {
	Language lang.Tag
	Vars     map[string]string
	Repos    []repository.SessionRepo
	Targets  []workflowgraph.HandoffTarget
	Caps     *agentcapabilities.AgentCapabilities
}

// Instructions renders the Agent's declared contracts and workspace context.
func (p Prompt) Instructions() string {
	var b strings.Builder
	if p.Caps.Clarify() {
		b.WriteString(runInputSeed(p))
	}
	b.WriteString(capabilityContracts(p.Language, p.Caps))
	if !p.Caps.Clarify() {
		b.WriteString(prompts.Text(p.Language, prompts.ContractOutcome, nil))
		b.WriteString(downstreamHandoffText(p.Language, p.Targets))
	}
	b.WriteString(multiRepoLayoutText(p))
	return b.String()
}

const booleanTextFalse = "false"

// downstreamHandoffText tells the agent who runs after it and that
// node_complete must carry a handoff for them, on success and on failure.
func downstreamHandoffText(l lang.Tag, targets []workflowgraph.HandoffTarget) string {
	if len(targets) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.RuntimeDownstream, prompts.Args{
		"Targets": workflowgraph.HandoffTargetsText(l, targets),
		"Max":     workflowgraph.HandoffMaxRunes,
	})
}

// capabilityContracts renders the platform protocol an Agent's capabilities
// imply: one field contract per declared product, the clarify dialogue rules,
// plan progress tracking and the preview protocol.
func capabilityContracts(l lang.Tag, caps *agentcapabilities.AgentCapabilities) string {
	if caps == nil {
		return ""
	}
	var b strings.Builder
	for _, w := range caps.Writes {
		b.WriteString(agentcapabilities.SchemaContract(l, w.Schema))
	}
	if caps.Clarify() {
		b.WriteString(prompts.Text(l, prompts.ContractClarify, nil))
	}
	if caps.TracksPlanProgress() {
		b.WriteString(prompts.Text(l, prompts.ContractPlanProgress, nil))
	}
	if caps.CanPreview() {
		b.WriteString(prompts.Text(l, prompts.ContractPreview, nil))
	}
	return b.String()
}

// runInputSeed lists the run inputs as opening context of a clarify dialogue.
func runInputSeed(req Prompt) string {
	var b strings.Builder
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeRunInputsIntro, nil))
	names := make([]string, 0, len(req.Vars))
	for name := range req.Vars {
		names = append(names, name)
	}
	slices.Sort(names)
	wrote := false
	for _, name := range names {
		text := strings.TrimSpace(req.Vars[name])
		if text == "" || text == booleanTextFalse {
			continue
		}
		if !wrote {
			b.WriteString("\n")
			wrote = true
		}
		fmt.Fprintf(&b, "- %s: %s\n", name, text)
	}
	if !wrote {
		b.WriteString(prompts.Text(req.Language, prompts.RuntimeRunInputsNone, nil))
	}
	return b.String()
}

// multiRepoLayoutText describes the flat workspace layout for the agent: the
// workspace root is never a git repo and every repository — even a lone one —
// lives at /root/workspace/<name>/. Returns "" when no repos are configured
// (a pure artifact flow / empty workspace).
func multiRepoLayoutText(req Prompt) string {
	repos := req.Repos
	if len(repos) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeReposHeader, nil))
	for _, r := range repos {
		fmt.Fprintf(&b, "  - `%s` → `%s/`\n", r.RepoDirName, "/root/workspace/"+r.RepoDirName)
	}
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeReposFooter, nil))
	return b.String()
}
