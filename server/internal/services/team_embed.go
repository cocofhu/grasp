package services

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

//go:embed all:team_embed
var teamEmbedFS embed.FS

const teamEmbedRoot = "team_embed"

// TeamRoleTemplate describes one built-in workflow Agent template.
type TeamRoleTemplate struct {
	ID          string `json:"id"`
	EmbedName   string `json:"embedName"`
	RoleLabelZH string `json:"roleLabelZh"`
	// Capabilities is the template's declared capability set (from agent.json).
	Capabilities *models.AgentCapabilities `json:"capabilities,omitempty"`
}

// TeamEngineerTemplates are the built-in workflow Agents, in workflow order.
var TeamEngineerTemplates = []TeamRoleTemplate{
	{ID: "clarify", EmbedName: "ClarifyAgent", RoleLabelZH: "需求澄清"},
	{ID: "implement", EmbedName: "ImplementAgent", RoleLabelZH: "实现"},
	{ID: "test_review", EmbedName: "TestReviewAgent", RoleLabelZH: "测试评审"},
	{ID: "deliver", EmbedName: "DeliverAgent", RoleLabelZH: "交付"},
}

// AllCreateTemplates returns the built-in templates with their capabilities.
func AllCreateTemplates() []TeamRoleTemplate {
	out := make([]TeamRoleTemplate, 0, len(TeamEngineerTemplates))
	for _, t := range TeamEngineerTemplates {
		if tmpl, err := loadTeamAgentTemplate(t.EmbedName, lang.ZH); err == nil {
			t.Capabilities = tmpl.Capabilities
		}
		out = append(out, t)
	}
	return out
}

// TeamRoleByID returns a built-in template by id.
func TeamRoleByID(id string) (TeamRoleTemplate, bool) {
	id = strings.TrimSpace(id)
	for _, t := range TeamEngineerTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return TeamRoleTemplate{}, false
}

// EngineerDisplayName builds "{prefix}{roleLabel}".
func EngineerDisplayName(prefix, roleLabelZH string) string {
	return strings.TrimSpace(prefix) + strings.TrimSpace(roleLabelZH)
}

// templateWorkDir is the role pack workspace for language l. The Chinese
// originals keep the Agent workspace name; translations sit beside them.
func templateWorkDir(l lang.Tag) string {
	if l = lang.OrDefault(l); l != lang.ZH {
		return WorkDirName + "." + string(l)
	}
	return WorkDirName
}

// loadTeamAgentTemplate loads a role pack with its workspace in language l.
func loadTeamAgentTemplate(embedName string, l lang.Tag) (Agent, error) {
	embedName = strings.TrimSpace(embedName)
	if embedName == "" {
		return Agent{}, fmt.Errorf("empty team template name")
	}
	cfgPath := path.Join(teamEmbedRoot, embedName, "agent.json")
	raw, err := teamEmbedFS.ReadFile(cfgPath)
	if err != nil {
		return Agent{}, fmt.Errorf("read team embed agent.json for %s: %w", embedName, err)
	}
	var cfg agentConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Agent{}, fmt.Errorf("parse team embed agent.json for %s: %w", embedName, err)
	}
	files, err := readTeamEmbedWorkspaceFiles(path.Join(teamEmbedRoot, embedName, templateWorkDir(l)))
	if err != nil {
		return Agent{}, err
	}
	if embedName == "DeliverAgent" {
		for i := range files {
			if files[i].Path == "skills/git-mr/SKILL.md" {
				files[i].Content = deliverySkill(files[i].Content, l)
			}
		}
	}
	env := map[string]string{}
	for k, v := range cfg.Env {
		env[k] = v
	}
	mcp := cfg.MCP
	if len(mcp) == 0 {
		mcp = DefaultPlatformMCP()
	}
	layout := AgentLayout{}
	if cfg.Layout != nil {
		layout = *cfg.Layout
	}
	return Agent{
		InheritModel: cfg.InheritModel,
		Name:         embedName,
		AcpBackend:   NormalizeAcpBackend(string(cfg.AcpBackend)),
		Files:        files,
		MCP:          mcp,
		Env:          env,
		Layout:       layout,
		Capabilities: cfg.Capabilities,
	}, nil
}

func deliverySkill(template string, l lang.Tag) string {
	providers := codehosting.Builtins()
	gitLab, _ := providers.Lookup(hostingapi.GitLab)
	gitHub, _ := providers.Lookup(hostingapi.GitHub)
	ctx := context.Background()
	return strings.NewReplacer(
		"{{deliver-gitlab}}", gitLab.DeliveryInstructions(ctx, l),
		"{{deliver-github}}", gitHub.DeliveryInstructions(ctx, l),
	).Replace(template)
}

// ApplyCreateTemplate overlays an embedded role pack onto a new Agent.
// Workspace files come from the pack in the Agent's language; any
// client-supplied files (e.g. auth config) are merged on top. Request
// env/MCP/backend overlay pack defaults.
func ApplyCreateTemplate(templateID string, agent *Agent) error {
	role, ok := TeamRoleByID(templateID)
	if !ok {
		return fmt.Errorf("unknown templateId %s", templateID)
	}
	if err := validateAgentLanguage(agent.Language); err != nil {
		return err
	}
	tmpl, err := loadTeamAgentTemplate(role.EmbedName, lang.Tag(agent.Language))
	if err != nil {
		return err
	}
	extras := agent.Files
	agent.Files = tmpl.Files
	for _, f := range extras {
		if strings.TrimSpace(f.Path) == "" {
			continue
		}
		agent.Files = upsertAgentFile(agent.Files, f.Path, f.Content)
	}
	if len(agent.MCP) == 0 {
		agent.MCP = tmpl.MCP
	}
	mergedEnv := map[string]string{}
	for k, v := range tmpl.Env {
		mergedEnv[k] = v
	}
	for k, v := range agent.Env {
		k = strings.TrimSpace(k)
		if k != "" {
			mergedEnv[k] = v
		}
	}
	agent.Env = mergedEnv
	if strings.TrimSpace(string(agent.AcpBackend)) == "" {
		agent.AcpBackend = tmpl.AcpBackend
	}
	if strings.TrimSpace(agent.Layout.ConfigRoot) == "" && strings.TrimSpace(tmpl.Layout.ConfigRoot) != "" {
		agent.Layout.ConfigRoot = tmpl.Layout.ConfigRoot
	}
	if strings.TrimSpace(agent.Layout.WorkspaceDir) == "" {
		if strings.TrimSpace(tmpl.Layout.WorkspaceDir) != "" {
			agent.Layout.WorkspaceDir = tmpl.Layout.WorkspaceDir
		} else {
			agent.Layout.WorkspaceDir = DefaultWorkspaceDir
		}
	}
	if agent.Capabilities == nil {
		agent.Capabilities = tmpl.Capabilities.Clone()
	}
	return nil
}

func readTeamEmbedWorkspaceFiles(root string) ([]AgentFile, error) {
	if _, err := fs.Stat(teamEmbedFS, root); err != nil {
		return nil, fmt.Errorf("team embed workspace missing %s: %w (rebuild image with team_embed/*.md included)", root, err)
	}
	var out []AgentFile
	prefix := strings.TrimSuffix(root, "/") + "/"
	err := fs.WalkDir(teamEmbedFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, prefix)
		rel = path.Clean(rel)
		if rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
			return nil
		}
		b, err := teamEmbedFS.ReadFile(p)
		if err != nil {
			return err
		}
		out = append(out, AgentFile{Path: rel, Content: string(b)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk team embed workspace %s: %w", root, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("team embed workspace empty %s (check Docker .md allowlist for team_embed)", root)
	}
	return out, nil
}

// loadDefaultWorkflowEnvelope reads the built-in default workflow
// (需求澄清 → 实现 → 测试评审 → 交付, fail → 实现).
func loadDefaultWorkflowEnvelope() (models.ExportEnvelope, error) {
	raw, err := teamEmbedFS.ReadFile(path.Join(teamEmbedRoot, "default-workflow.json"))
	if err != nil {
		return models.ExportEnvelope{}, fmt.Errorf("read default workflow embed: %w", err)
	}
	env, err := ValidateImport(raw)
	if err != nil {
		return models.ExportEnvelope{}, err
	}
	env.Name = OnboardingWorkflowName
	env.NeedsRepo = true
	return env, nil
}

// onboardingTemplateAgent loads a built-in template as the Agent onboarding
// saves, speaking the wizard's language.
func onboardingTemplateAgent(role TeamRoleTemplate, l lang.Tag) (Agent, error) {
	tmpl, err := loadTeamAgentTemplate(role.EmbedName, l)
	if err != nil {
		return Agent{}, err
	}
	tmpl.Language = string(l)
	tmpl.Env = stripTokenKeysFromEnvMap(tmpl.Env)
	return tmpl, nil
}
