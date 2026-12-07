package runtime

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

const booleanTextFalse = "false"

func (c *acpProvider) buildAgentPrompt(req NodeReq, seeded []string, sb *sandbox.Sandbox) string {
	l := req.Language
	var b strings.Builder
	b.WriteString(str2(req.Config["prompt"]))
	if req.Caps.Clarify() {
		b.WriteString(runInputSeed(req))
	}
	b.WriteString(upstreamHandoffText(l, req.UpstreamHandoff))
	if len(seeded) > 0 {
		b.WriteString(prompts.Text(l, prompts.ContractUpstreamArtifactsHeader, nil))
		for _, n := range seeded {
			fmt.Fprintf(&b, "- `%s`\n", n)
		}
	}
	if note, ok := c.stuckNotes.Load(reactKey(req)); ok {
		b.WriteString(models.StuckRetryNoteFor(l, note.(string)))
	}
	b.WriteString(capabilityContracts(l, req.Caps))
	if req.Caps.CanPreview() && slices.ContainsFunc(c.resolvedMCPSpecs(req), func(spec sandbox.MCPServerSpec) bool {
		return strings.TrimSpace(spec.Name) == "chrome-devtools"
	}) {
		b.WriteString(prompts.Text(l, prompts.ContractBrowserUpload, nil))
	}
	// A clarify Agent must not see the outcome contract before the human
	// confirms; the confirm turn introduces node_complete.
	if !req.Caps.Clarify() {
		b.WriteString(prompts.Text(l, prompts.ContractOutcome, nil))
		b.WriteString(downstreamHandoffText(l, req.Downstream))
	}
	if layout := multiRepoLayoutText(req); layout != "" {
		b.WriteString(layout)
	}
	b.WriteString(sandboxResourcesText(l, promptMemoryMB(sb)))
	b.WriteString(timeLimitsText(req, c.agentIdle()))
	return strings.TrimSpace(b.String())
}

// downstreamHandoffText tells the agent who runs after it and that
// node_complete must carry a handoff for them, on success and on failure.
func downstreamHandoffText(l lang.Tag, targets []models.HandoffTarget) string {
	if len(targets) == 0 {
		return ""
	}
	return prompts.Text(l, prompts.RuntimeDownstream, prompts.Args{
		"Targets": models.HandoffTargetsText(l, targets),
		"Max":     models.HandoffMaxRunes,
	})
}

// upstreamHandoffText shows the handoff the routing upstream node left.
func upstreamHandoffText(l lang.Tag, h *models.UpstreamHandoff) string {
	if h == nil || strings.TrimSpace(h.Text) == "" {
		return ""
	}
	name := strings.TrimSpace(h.Label)
	if name == "" {
		name = h.NodeID
	}
	return prompts.Text(l, prompts.RuntimeUpstream, prompts.Args{
		"Name":     name,
		"Failed":   h.Status == models.NodeRunStatusFailed,
		"Platform": h.Source == models.HandoffSourcePlatform,
		"Text":     strings.TrimSpace(h.Text),
	})
}

// promptMemoryMB prefers the limit the gateway resolved for this sandbox, so
// prompts stay accurate when Grasp sends no memory override.
func promptMemoryMB(sb *sandbox.Sandbox) int {
	if sb != nil && sb.MemoryMB > 0 {
		return int(sb.MemoryMB)
	}
	return sandbox.DefaultMemoryMB()
}

// sandboxResourcesText tells the agent its sandbox memory budget. Exceeding it
// OOM-kills the whole sandbox and the node restarts from scratch, and agents
// that fan out parallel tool calls (several builds/tests at once) hit it first.
// Returns "" when no platform limit is configured.
func sandboxResourcesText(l lang.Tag, memoryMB int) string {
	if memoryMB <= 0 {
		return ""
	}
	return prompts.Text(l, prompts.RuntimeResources, prompts.Args{"MemoryMB": memoryMB, "HeapMB": memoryMB * 3 / 8})
}

// timeLimitsText tells the Agent when the platform will stop it: after idle
// with no output, CPU or IO, and when the node's own time limit is used up.
func timeLimitsText(req NodeReq, idle time.Duration) string {
	l := req.Language
	var b strings.Builder
	if idle > 0 {
		b.WriteString(prompts.Text(l, prompts.RuntimeTimeLimitsIdle, prompts.Args{"Minutes": max(1, int(idle/time.Minute))}))
	}
	if v, ok := toInt(req.Config["timeout"]); ok && v > 0 {
		b.WriteString(prompts.Text(l, prompts.RuntimeTimeLimitsTotal, prompts.Args{"Minutes": v}))
	}
	if b.Len() == 0 {
		return ""
	}
	return prompts.Text(l, prompts.RuntimeTimeLimitsHeader, nil) + b.String()
}

// capabilityContracts renders the platform protocol an Agent's capabilities
// imply: one field contract per declared product, the clarify dialogue rules,
// plan progress tracking and the preview protocol.
func capabilityContracts(l lang.Tag, caps *models.AgentCapabilities) string {
	if caps == nil {
		return ""
	}
	var b strings.Builder
	for _, w := range caps.Writes {
		b.WriteString(models.SchemaContract(l, w.Schema))
	}
	if caps.Clarify() {
		b.WriteString(prompts.Text(l, prompts.ContractClarify, nil))
	}
	if caps.TracksPlanProgress() {
		b.WriteString(prompts.Text(l, prompts.ContractPlanProgress, nil))
	}
	if caps.CanPreview() {
		b.WriteString(prompts.Text(l, prompts.ContractPreview, nil))
		if caps.Clarify() {
			b.WriteString(previewControlContracts(l))
		}
	}
	return b.String()
}

// previewControlContracts covers page control and the Live index of a
// preview-capable Agent that talks with the user.
func previewControlContracts(l lang.Tag) string {
	return prompts.Text(l, prompts.ContractPreviewPageControl, nil) + prompts.Text(l, prompts.ContractPreviewLiveIndex, nil)
}

// runInputSeed lists the run inputs as opening context of a clarify dialogue.
func runInputSeed(req NodeReq) string {
	var b strings.Builder
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeRunInputsIntro, nil))
	names := make([]string, 0, len(req.Vars))
	for name := range req.Vars {
		names = append(names, name)
	}
	slices.Sort(names)
	wrote := false
	for _, name := range names {
		v := req.Vars[name]
		if models.IsBlankVar(v) {
			continue
		}
		text := strings.TrimSpace(models.VarDisplayText(v))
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

// upstreamArtifacts lists this run's existing artifact names so the agent can
// pull them on demand through the read_artifact MCP tool. It deliberately does
// NOT write anything into the workspace: seeding files under .grasp/artifacts/
// polluted the node's code-change report (they showed up as untracked changes)
// and is unnecessary, since the grasp-tool MCP is always mounted in-sandbox.
func (c *acpProvider) upstreamArtifacts(req NodeReq) []string {
	infos, err := c.host.ListArtifacts(req.RunID, req.Token)
	if err != nil || len(infos) == 0 {
		return nil
	}
	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	return names
}

// multiRepoLayoutText describes the flat workspace layout for the agent: the
// workspace root is never a git repo and every repository — even a lone one —
// lives at /root/workspace/<name>/. Returns "" when no repos are configured
// (a pure artifact flow / empty workspace).
func multiRepoLayoutText(req NodeReq) string {
	repos := resolveRepos(req)
	if len(repos) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeReposHeader, nil))
	for _, r := range repos {
		fmt.Fprintf(&b, "  - `%s` → `%s/`\n", r.Name, repoWorkspacePath(r.Name))
	}
	b.WriteString(prompts.Text(req.Language, prompts.RuntimeReposFooter, nil))
	return b.String()
}

// clarifyPreviewExtras repeats a clarify Agent's preview protocol for chats
// that do not carry its opening prompt (visitor lanes).
func clarifyPreviewExtras(req NodeReq) string {
	if !req.Caps.Clarify() || !req.Caps.CanPreview() {
		return ""
	}
	return prompts.Text(req.Language, prompts.ContractPreview, nil) + previewControlContracts(req.Language)
}

// reviewCapabilityExtras is the review-phase toolset note for auto Agents
// with review on: Agents that never commit are told so, and preview-capable
// Agents get the page_* and Live instructions.
func reviewCapabilityExtras(req NodeReq) string {
	caps := req.Caps
	if !caps.ReviewEnabled() {
		return ""
	}
	key := prompts.ContractReviewCapabilityDev
	if !caps.CommitsCode() {
		key = prompts.ContractReviewCapabilityDesign
	}
	out := prompts.Text(req.Language, key, nil)
	if caps.CanPreview() {
		out += previewControlContracts(req.Language)
	}
	return out
}

// liveVariantSkillDir is the platform skill copied in when Live variants are on.
const liveVariantSkillDir = "skills/live-variants"

// liveVariantsEnabled shares the capability gate with the engine and API.
func liveVariantsEnabled(req NodeReq) bool {
	return models.LiveVariantsEnabled(req.Caps)
}

// liveVariantSkills returns the platform skill dirs to embed for req.
func liveVariantSkills(req NodeReq) []string {
	if !liveVariantsEnabled(req) {
		return nil
	}
	return []string{liveVariantSkillDir}
}

// isLiveTurn reports whether this turn has an operable Live request or context.
func isLiveTurn(req NodeReq, human string) bool {
	if req.LiveTurn != nil {
		return *req.LiveTurn
	}
	// Older pending turns may arrive without a structured Live flag.
	return strings.Contains(human, "## Live 变体请求") || strings.Contains(human, "## Live 上下文\n")
}

// liveVariantPromptExtras is injected only on Live turns, every time: a resumed
// dialogue can still contain the Agent's own rule that forbids source edits.
func liveVariantPromptExtras(req NodeReq, human string) string {
	if !liveVariantsEnabled(req) || !isLiveTurn(req, human) {
		return ""
	}
	out := prompts.Text(req.Language, prompts.ContractPreviewLive, nil)
	switch {
	case req.Caps.Clarify():
		out += prompts.Text(req.Language, prompts.ContractClarifyLive, nil)
	case !req.Caps.CommitsCode():
		out += prompts.Text(req.Language, prompts.ContractDesignLive, nil)
	}
	return out
}
