package app

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	projectapi "github.com/cocofhu/grasp/internal/project/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/google/uuid"
)

const (
	// OnboardingWorkflowName is the first-install published workflow in Chinese;
	// see onboardingLocales for every language.
	OnboardingWorkflowName = "默认工作流"
	// OnboardingWorkflowNameEN is the first-install published workflow in English.
	OnboardingWorkflowNameEN = "Default Workflow"
	// OnboardingSoloAgentName is the role-free Agent created for Solo sessions.
	OnboardingSoloAgentName = "Solo"
)

// OnboardingRequiredTemplateIDs must all be part of the onboarding team.
var OnboardingRequiredTemplateIDs = []string{"clarify", "implement", "test_review", "deliver"}

type WorkflowBootstrap interface {
	Get(id string) (workflowapi.Definition, bool)
	List() []workflowapi.Definition
	Save(*workflowapi.Definition) error
	Publish(id string) (workflowapi.Definition, error)
	UpdateShowOnHome(id string, show bool) (workflowapi.Definition, error)
	Delete(id string) error
}

type WorkflowBaselineInput interface {
	ValidateName(name, excludeID string) error
	BoundRepos([]models.RepoChoice) ([]models.RepoChoice, error)
	ValidateImport([]byte) (models.ExportEnvelope, error)
}

type Projects interface {
	List() ([]projectapi.Project, error)
	Update(string, projectapi.Input) (*projectapi.Project, error)
	Create(projectapi.Input, string) (*projectapi.Project, error)
	NameTaken(name, exceptID string) bool
}

// Service configures the built-in team, a role-free Solo Agent and the default workflow.
type Service struct {
	Skills        *agentcatalog.Service
	SharedAgent   *agentcatalog.Shared
	WF            WorkflowBootstrap
	workflowInput WorkflowBaselineInput
	models        *ModelSelection
	Projects      Projects
}

// NewService wires dependencies. Model configurations and credentials are resolved by reference.
func NewService(skills *agentcatalog.Service, shared *agentcatalog.Shared, wf WorkflowBootstrap, workflowInput WorkflowBaselineInput, models *ModelSelection, projects Projects) *Service {
	return &Service{Skills: skills, SharedAgent: shared, WF: wf, workflowInput: workflowInput, models: models, Projects: projects}
}

// CreateFromBaseline clones the embedded first-install workflow into a new
// published workflow. It does not modify the existing onboarding workflow.
func (s *Service) CreateFromBaseline(req api.CreateBaselineWorkflowRequest) (workflowapi.Definition, error) {
	name := strings.TrimSpace(req.Name)
	if err := s.workflowInput.ValidateName(name, ""); err != nil {
		return workflowapi.Definition{}, err
	}
	repos, err := s.workflowInput.BoundRepos(req.Repos)
	if err != nil {
		return workflowapi.Definition{}, err
	}
	if len(repos) == 0 {
		return workflowapi.Definition{}, api.ErrBaselineReposRequired
	}
	envelope, err := loadDefaultWorkflowEnvelope(s.workflowInput.ValidateImport)
	if err != nil {
		return workflowapi.Definition{}, err
	}
	set := BaselineOnboardingSet(s.existingAgentNames())
	if set == "" {
		return workflowapi.Definition{}, api.ErrOnboardingAgentsIncomplete
	}
	if set == string(lang.EN) {
		rebindBaselineProfilesToEnglish(&envelope.Graph)
		localizeOnboardingGraph(&envelope.Graph, onboardingLocaleEN)
	}
	if err := envelope.Graph.Validate(); err != nil {
		return workflowapi.Definition{}, fmt.Errorf("default workflow graph invalid: %w", err)
	}
	if err := s.requireBaselineAgents(set); err != nil {
		return workflowapi.Definition{}, err
	}

	wf := workflowapi.Definition{
		ID:          "wf-" + uuid.NewString()[:8],
		Name:        name,
		Description: onboardingLocaleFor(set).BaselineDesc,
		NeedsRepo:   true,
		Graph:       envelope.Graph,
		Defaults:    withBoundRepos(envelope.Defaults, repos),
	}
	if err := s.WF.Save(&wf); err != nil {
		return workflowapi.Definition{}, err
	}
	published, err := s.WF.Publish(wf.ID)
	if err != nil {
		_ = s.WF.Delete(wf.ID)
		return workflowapi.Definition{}, fmt.Errorf("publish baseline workflow: %w", err)
	}
	// Align with Bootstrap: Save still forces showOnHome=false; open Home after publish.
	published, err = s.WF.UpdateShowOnHome(published.ID, true)
	if err != nil {
		_ = s.WF.Delete(published.ID)
		return workflowapi.Definition{}, fmt.Errorf("show workflow on home: %w", err)
	}
	return published, nil
}

func (s *Service) existingAgentNames() []string {
	if s.Skills == nil {
		return nil
	}
	list := s.Skills.List()
	names := make([]string, 0, len(list))
	for _, a := range list {
		names = append(names, a.Name)
	}
	return names
}

// rebindBaselineProfilesToEnglish points the embedded Chinese agent_profile
// refs at the English canonical names. Existing Agent files are not written.
func rebindBaselineProfilesToEnglish(g *models.Graph) {
	if g == nil {
		return
	}
	mapping := make(map[string]string, len(agentcatalog.CanonicalOnboardingNames(lang.ZH)))
	for i, zh := range agentcatalog.CanonicalOnboardingNames(lang.ZH) {
		mapping[zh] = agentcatalog.CanonicalOnboardingNames(lang.EN)[i]
	}
	for i := range g.Nodes {
		cfg := g.Nodes[i].Config
		if cfg == nil {
			continue
		}
		cur := models.AgentProfile(cfg)
		next, ok := mapping[cur]
		if !ok {
			continue
		}
		models.SetAgentProfile(cfg, next)
		if g.Nodes[i].Label == cur {
			g.Nodes[i].Label = next
		}
	}
}

// requireBaselineAgents rejects a workflow whose selected canonical Agents are not configured.
func (s *Service) requireBaselineAgents(set string) error {
	names := agentcatalog.CanonicalOnboardingNames(lang.ZH)
	if set == string(lang.EN) {
		names = agentcatalog.CanonicalOnboardingNames(lang.EN)
	}
	for _, name := range names {
		agent, ok := s.Skills.Get(name)
		if ok && s.SharedAgent != nil {
			agent = agentcatalog.ExtendOverlay(s.SharedAgent.Get(), agent)
		}
		if !ok || agent.ModelBinding == nil {
			return fmt.Errorf("Agent %s is not configured; complete onboarding first", name)
		}
		if err := modelrouting.ValidateConfigurationReference(agent.ModelBinding); err != nil {
			return fmt.Errorf("Agent %s: %w", agent.Name, err)
		}
		configuration, err := s.models.requireModelConfiguration(agent.ModelBinding.ConfigurationID)
		if err != nil {
			return fmt.Errorf("Agent %s: %w", agent.Name, err)
		}
		if configuration.Backend != agent.AcpBackend {
			return fmt.Errorf("Agent %s: model configuration belongs to another coding tool", agent.Name)
		}
	}
	return nil
}

// Bootstrap binds the selected saved models and Git authorizations to the chosen
// role templates, then publishes the default workflow. It never starts a run.
func (s *Service) Bootstrap(req api.OnboardingBootstrapRequest) (api.OnboardingBootstrapResult, error) {
	configuration, err := s.models.requireModelConfigurationSet(req.ModelConfigurationID, req.ModelConfigurationIDs)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	loc := onboardingLocaleFor(req.Language)
	region := strings.TrimSpace(req.Region)
	team, err := resolveOnboardingTeam(req.Language, req.Agents)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	nameMap := make(map[string]string, len(team))
	for _, m := range team {
		nameMap[m.Role.RoleLabelZH] = m.Name
	}

	envelope, err := loadDefaultWorkflowEnvelope(s.workflowInput.ValidateImport)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	localizeOnboardingWorkflow(&envelope, loc)
	assignOnboardingAgentProfiles(&envelope.Graph, nameMap)
	for _, role := range agentcatalog.TeamTemplates() {
		if _, ok := nameMap[role.RoleLabelZH]; !ok {
			dropOnboardingAgentNode(&envelope.Graph, role.ID)
		}
	}

	templates := make([]agentapi.Agent, 0, len(team))
	for _, m := range team {
		tmpl, err := onboardingTemplateAgent(m.Role, loc.Language)
		if err != nil {
			return api.OnboardingBootstrapResult{}, err
		}
		tmpl.Name = m.Name
		selected := configuration
		configurationIDs := req.ModelConfigurationIDs
		if m.ModelConfigurationID != "" {
			configurationIDs = m.ModelConfigurationIDs
			selected, err = s.models.requireModelConfigurationSet(m.ModelConfigurationID, configurationIDs)
			if err != nil {
				return api.OnboardingBootstrapResult{}, err
			}
		}
		tmpl.AcpBackend = selected.Backend
		tmpl.InheritModel = false
		tmpl.ModelBinding = &modelrouting.Binding{Kind: modelrouting.BindingConfiguration, ConfigurationID: selected.ID, ConfigurationIDs: append([]string(nil), configurationIDs...)}
		tmpl.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend(tmpl.AcpBackend)
		if strings.TrimSpace(tmpl.Layout.WorkspaceDir) == "" {
			tmpl.Layout.WorkspaceDir = agentcatalog.DefaultWorkspaceDir
		}
		if tmpl.Env == nil {
			tmpl.Env = map[string]string{}
		}
		tmpl.Env = envauth.StripTemplateSecrets(tmpl.Env)
		delete(tmpl.Env, runtime.EnvCodeBuddyRegion)
		delete(tmpl.Env, runtime.EnvTraeRegion)
		applyOnboardingAgentRegion(tmpl.Env, string(selected.Backend), region)
		templates = append(templates, tmpl)
	}

	repo, err := s.onboardingRepo(req)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	if err := s.seedSharedMCP(); err != nil {
		return api.OnboardingBootstrapResult{}, err
	}

	agentIDs := make([]string, 0, len(templates))
	for _, tmpl := range templates {
		if _, ok := s.Skills.Get(tmpl.Name); ok {
			// Re-entry keeps the saved Agent. Only missing canonical names are created.
			agentIDs = append(agentIDs, tmpl.Name)
			continue
		}
		if err := s.Skills.Save(tmpl); err != nil {
			return api.OnboardingBootstrapResult{}, fmt.Errorf("save agent %s: %w", tmpl.Name, err)
		}
		agentIDs = append(agentIDs, tmpl.Name)
	}

	soloLanguageKept, err := ensureOnboardingSolo(s.Skills, loc, configuration, req.ModelConfigurationIDs, region)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("configure Solo agent: %w", err)
	}

	wf, err := s.upsertDefaultWorkflow(envelope, repo)
	if err != nil {
		return api.OnboardingBootstrapResult{}, err
	}
	published, err := s.WF.Publish(wf.ID)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("publish workflow: %w", err)
	}
	published, err = s.WF.UpdateShowOnHome(published.ID, true)
	if err != nil {
		return api.OnboardingBootstrapResult{}, fmt.Errorf("show workflow on home: %w", err)
	}

	return api.OnboardingBootstrapResult{
		AgentIDs:         agentIDs,
		SoloAgentID:      OnboardingSoloAgentName,
		SoloLanguageKept: soloLanguageKept,
		WorkflowID:       published.ID,
		Published:        published.Status() == workflowapi.WorkflowStatusPublished,
	}, nil
}

type onboardingTeamMember struct {
	Role                  agentapi.TeamRoleTemplate
	Name                  string
	ModelConfigurationID  string
	ModelConfigurationIDs []string
}

// resolveOnboardingTeam turns the wizard's choices into the Agents to save, in
// workflow order. Empty choices keep every template under the language's
// canonical names. A submitted team must include all four, and each name must
// match that canonical name.
func resolveOnboardingTeam(lang string, choices []api.OnboardingAgentChoice) ([]onboardingTeamMember, error) {
	canonical := canonicalOnboardingNames(lang)
	if len(choices) == 0 {
		out := make([]onboardingTeamMember, 0, len(agentcatalog.TeamTemplates()))
		for i, role := range agentcatalog.TeamTemplates() {
			out = append(out, onboardingTeamMember{Role: role, Name: canonical[i]})
		}
		return out, nil
	}
	picked := map[string]api.OnboardingAgentChoice{}
	for _, c := range choices {
		id := strings.TrimSpace(c.TemplateID)
		if _, ok := agentcatalog.TeamRoleByID(id); !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateUnknown, fmt.Sprintf("unknown template %q", id), map[string]any{"template": id})
		}
		if _, dup := picked[id]; dup {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateDuplicate, fmt.Sprintf("duplicate template %q", id), map[string]any{"template": id})
		}
		picked[id] = c
	}
	for _, id := range OnboardingRequiredTemplateIDs {
		if _, ok := picked[id]; !ok {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingTemplateRequired, fmt.Sprintf("template %q is required", id), map[string]any{"template": id})
		}
	}
	out := make([]onboardingTeamMember, 0, len(agentcatalog.TeamTemplates()))
	seen := map[string]bool{}
	for i, role := range agentcatalog.TeamTemplates() {
		c := picked[role.ID]
		name := canonical[i]
		if custom := strings.TrimSpace(c.Name); custom != "" {
			normalized, err := agentcatalog.NormalizeAndValidateAgentName(custom)
			if err != nil {
				return nil, err
			}
			if normalized != name {
				return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameFixed, fmt.Sprintf("agent name %q must be %q", normalized, name), map[string]any{"agent": normalized, "expected": name})
			}
			name = normalized
		}
		if seen[name] {
			return nil, apperr.Wrap(api.ErrOnboardingInvalidTeam, http.StatusBadRequest, apperr.OnboardingAgentNameDuplicate, fmt.Sprintf("duplicate agent name %q", name), map[string]any{"agent": name})
		}
		seen[name] = true
		out = append(out, onboardingTeamMember{Role: role, Name: name, ModelConfigurationID: strings.TrimSpace(c.ModelConfigurationID), ModelConfigurationIDs: append([]string(nil), c.ModelConfigurationIDs...)})
	}
	return out, nil
}

// assignOnboardingAgentProfiles points each template node at its chosen Agent
// name in one pass, so a custom name equal to another template label cannot chain.
// The node label follows the name so the canvas shows what the user chose.
func assignOnboardingAgentProfiles(g *models.Graph, nameMap map[string]string) {
	if g == nil {
		return
	}
	for i := range g.Nodes {
		cfg := g.Nodes[i].Config
		if cfg == nil {
			continue
		}
		if name, ok := nameMap[models.AgentProfile(cfg)]; ok {
			models.SetAgentProfile(cfg, name)
			g.Nodes[i].Label = name
		}
	}
}

// dropOnboardingAgentNode removes an unchosen template node: its forward
// predecessors are wired straight to its forward successors (pass / plain
// outlets), rollback edges into or out of it are dropped, and output results
// that read its products are removed.
func dropOnboardingAgentNode(g *models.Graph, nodeID string) {
	if g == nil {
		return
	}
	idx := -1
	for i, n := range g.Nodes {
		if n.ID == nodeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	var incoming, outgoing []models.Edge
	kept := make([]models.Edge, 0, len(g.Edges))
	for _, e := range g.Edges {
		switch {
		case e.Target == nodeID && e.Source != nodeID:
			if e.KindOrDefault() == models.EdgeSuccess {
				incoming = append(incoming, e)
			}
		case e.Source == nodeID && e.Target != nodeID:
			if e.KindOrDefault() == models.EdgeSuccess && (e.SourceHandle == "" || e.SourceHandle == string(models.GateActionKeywordPass)) {
				outgoing = append(outgoing, e)
			}
		case e.Source == nodeID || e.Target == nodeID:
		default:
			kept = append(kept, e)
		}
	}
	exists := func(src, handle, dst string) bool {
		for _, e := range kept {
			if e.Source == src && e.SourceHandle == handle && e.Target == dst {
				return true
			}
		}
		return false
	}
	for _, in := range incoming {
		for _, out := range outgoing {
			if in.Source == out.Target || exists(in.Source, in.SourceHandle, out.Target) {
				continue
			}
			kept = append(kept, models.Edge{
				ID:           "e_" + in.Source + "_" + out.Target,
				Source:       in.Source,
				SourceHandle: in.SourceHandle,
				Target:       out.Target,
				Kind:         models.EdgeSuccess,
			})
		}
	}
	g.Edges = kept
	g.Nodes = append(g.Nodes[:idx:idx], g.Nodes[idx+1:]...)
	ref := "nodes." + nodeID + "."
	for i := range g.Nodes {
		if g.Nodes[i].Type != models.NodeTypeOutput || g.Nodes[i].Config == nil {
			continue
		}
		results, ok := g.Nodes[i].Config["results"].([]any)
		if !ok {
			continue
		}
		filtered := make([]any, 0, len(results))
		for _, r := range results {
			if s, ok := r.(string); ok && strings.Contains(s, ref) {
				continue
			}
			filtered = append(filtered, r)
		}
		g.Nodes[i].Config["results"] = filtered
	}
}

// soloMCPPresetIDs are the presets the onboarding Solo starts with, so
// computer use works out of the box. Blender is left out: its binary exists
// only on the desktop image, and some backends refuse to start a session when
// an MCP command is missing. grasp-desktop ships in every runtime bundle and
// answers with a notice when there is no desktop.
var soloMCPPresetIDs = []string{agentcatalog.MCPPresetGraspTool, agentcatalog.MCPPresetBrowser, agentcatalog.MCPPresetDesktop}

func soloDefaultMCP() []agentapi.MCPServer {
	out := make([]agentapi.MCPServer, 0, len(soloMCPPresetIDs))
	for _, id := range soloMCPPresetIDs {
		if m, ok := agentcatalog.MCPPresetServer(id); ok {
			out = append(out, m)
		}
	}
	return out
}

// seedSharedMCP gives a new workspace's shared Agent the browser MCP, so
// every Agent inherits it. An entry with the same name is left as is.
func (s *Service) seedSharedMCP() error {
	if s.SharedAgent == nil {
		return errors.New("shared agent service unavailable")
	}
	cfg := s.SharedAgent.Get()
	browser, _ := agentcatalog.MCPPresetServer(agentcatalog.MCPPresetBrowser)
	for _, m := range cfg.MCP {
		if strings.TrimSpace(m.Name) == browser.Name {
			return nil
		}
	}
	cfg.MCP = append(cfg.MCP, browser)
	return s.SharedAgent.Save(cfg)
}

// upsertDefaultWorkflow saves the default workflow. A non-empty repo is bound
// to it, also on an existing workflow that does not bind it yet.
func (s *Service) upsertDefaultWorkflow(envelope models.ExportEnvelope, repo string) (workflowapi.Definition, error) {
	graph := envelope.Graph
	if err := graph.Validate(); err != nil {
		return workflowapi.Definition{}, fmt.Errorf("default workflow graph invalid: %w", err)
	}

	var existing *workflowapi.Definition
	for _, wf := range s.WF.List() {
		if isOnboardingWorkflowName(wf.Name) {
			full, ok := s.WF.Get(wf.ID)
			if !ok {
				continue
			}
			existing = &full
			break
		}
	}
	desc := strings.TrimSpace(envelope.Description)
	var repos []models.RepoChoice
	if repo != "" {
		repos = []models.RepoChoice{{ProjectID: repo}}
	}
	// Template defaults only seed a new workflow; an existing one keeps the
	// user's defaults.
	if existing != nil {
		existing.Name = envelope.Name
		existing.Description = desc
		existing.NeedsRepo = true
		existing.Graph = graph
		existing.Defaults = withBoundRepos(existing.Defaults, repos)
		if err := s.WF.Save(existing); err != nil {
			return workflowapi.Definition{}, err
		}
		return *existing, nil
	}
	wf := workflowapi.Definition{
		ID:          uuid.NewString(),
		Name:        envelope.Name,
		Description: desc,
		NeedsRepo:   true,
		Graph:       graph,
		Defaults:    withBoundRepos(envelope.Defaults, repos),
	}
	if err := s.WF.Save(&wf); err != nil {
		return workflowapi.Definition{}, err
	}
	return wf, nil
}

// withBoundRepos returns a copy of defaults that also binds repos, keeping
// the repositories already bound and their order.
func withBoundRepos(defaults *models.WorkflowDefaults, repos []models.RepoChoice) *models.WorkflowDefaults {
	if len(repos) == 0 {
		return defaults
	}
	out := models.WorkflowDefaults{}
	if defaults != nil {
		out = *defaults
	}
	out.Repos = append([]models.RepoChoice(nil), out.Repos...)
	for _, r := range repos {
		bound := false
		for _, b := range out.Repos {
			bound = bound || b.ProjectID == r.ProjectID
		}
		if !bound {
			out.Repos = append(out.Repos, r)
		}
	}
	return &out
}

// onboardingRepo saves the wizard's repository and returns its id; empty when
// the wizard skipped it. A repository with the same URL is reused and takes
// the credential and commit author entered here.
func (s *Service) onboardingRepo(req api.OnboardingBootstrapRequest) (string, error) {
	url := strings.TrimSpace(req.RepoURL)
	if url == "" {
		return "", nil
	}
	if s.Projects == nil {
		return "", errors.New("project service unavailable")
	}
	in := projectapi.Input{
		RepoURL: url, DefaultBranch: req.RepoBranch,
		CredentialID: req.RepoCredentialID, CommitName: req.CommitName, CommitEmail: req.CommitEmail,
	}
	list, err := s.Projects.List()
	if err != nil {
		return "", err
	}
	for _, p := range list {
		if strings.TrimSpace(p.RepoURL) != url {
			continue
		}
		in.Name, in.Description, in.RepoDirName = p.Name, p.Description, p.RepoDirName
		if strings.TrimSpace(in.DefaultBranch) == "" {
			in.DefaultBranch = p.DefaultBranch
		}
		updated, err := s.Projects.Update(p.ID, in)
		if err != nil {
			return "", err
		}
		return updated.ID, nil
	}
	base := sandbox.RepoNameFromURL(url)
	if base == "" {
		base = "repo"
	}
	in.Name = base
	for suffix := 2; s.Projects.NameTaken(in.Name, ""); suffix++ {
		in.Name = fmt.Sprintf("%s-%d", base, suffix)
	}
	created, err := s.Projects.Create(in, "")
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

// applyOnboardingAgentRegion writes the Studio-managed region env key into an
// Agent env map for backends that require it (CodeBuddy / Trae). Empty region
// uses the same region defaults as the tool launcher.
func applyOnboardingAgentRegion(env map[string]string, backend, region string) {
	if env == nil {
		return
	}
	switch agentcatalog.NormalizeAcpBackend(backend) {
	case modelrouting.BackendCodeBuddy:
		if region == "" {
			region = "public"
		}
		env[runtime.EnvCodeBuddyRegion] = region
	case modelrouting.BackendTrae:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvTraeRegion] = region
	case modelrouting.BackendKimiCode:
		if region == "" {
			region = "intl"
		}
		env[runtime.EnvKimiCodeRegion] = region
	}
}
