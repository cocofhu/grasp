package app

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	installationapi "github.com/cocofhu/grasp/internal/installation/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/onboarding/api"
)

// TeamService orchestrates Create Agent Team bootstrap + scoped template creates.
type TeamService struct {
	Installation installationapi.ProfileReader
	Skills       agentapi.Provisioning
	models       *ModelSelection

	mu         sync.Mutex
	sessions   map[string]*api.TeamBootstrapSession
	sessionReq map[string]normalizedTeamReq
}

// NewTeamService wires dependencies.
func NewTeamService(installation installationapi.ProfileReader, skills agentapi.Provisioning, models *ModelSelection) *TeamService {
	return &TeamService{
		Installation: installation,
		Skills:       skills,
		models:       models,
		sessions:     map[string]*api.TeamBootstrapSession{},
		sessionReq:   map[string]normalizedTeamReq{},
	}
}

// ListTemplates returns the built-in Agent templates.
func (s *TeamService) ListTemplates() []agentapi.TeamRoleTemplate {
	return s.Skills.Builtins().AllCreateTemplates()
}

// GetSession returns a bootstrap session by id.
func (s *TeamService) GetSession(id string) (api.TeamBootstrapSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[strings.TrimSpace(id)]
	if !ok || sess == nil {
		return api.TeamBootstrapSession{}, api.ErrTeamSessionNotFound
	}
	cp := *sess
	cp.Events = append([]api.TeamBootstrapEvent(nil), sess.Events...)
	cp.Resources = append([]api.TeamBootstrapResource(nil), sess.Resources...)
	cp.AgentNames = append([]string(nil), sess.AgentNames...)
	return cp, nil
}

// Bootstrap creates engineer Agents in the existing installation.
func (s *TeamService) Bootstrap(req api.TeamBootstrapRequest) (api.TeamBootstrapSession, error) {
	norm, err := s.normalizeRequest(req)
	if err != nil {
		return api.TeamBootstrapSession{}, err
	}
	for _, role := range s.Skills.Builtins().TeamTemplates() {
		name := EngineerDisplayName(norm.Prefix, role.RoleLabelZH)
		if _, ok := s.Skills.Get(name); ok {
			return api.TeamBootstrapSession{}, fmt.Errorf("%w: %s", api.ErrTeamAgentConflict, name)
		}
	}

	sess := &api.TeamBootstrapSession{
		ID:        "team-" + uuid.NewString()[:12],
		Status:    api.TeamSessionStarting,
		Prefix:    norm.Prefix,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	s.mu.Lock()
	s.sessions[sess.ID] = sess
	s.sessionReq[sess.ID] = norm
	s.mu.Unlock()
	s.appendEvent(sess.ID, "sys", "bootstrap session "+sess.ID)

	go s.runBootstrap(sess.ID, norm)
	return s.GetSession(sess.ID)
}

// Retry continues engineer provisioning for a failed bootstrap session (existing agents are skipped).
func (s *TeamService) Retry(sessionID string) (api.TeamBootstrapSession, error) {
	sessionID = strings.TrimSpace(sessionID)
	cur, err := s.GetSession(sessionID)
	if err != nil {
		return api.TeamBootstrapSession{}, err
	}
	if cur.Status != api.TeamSessionFailed {
		return api.TeamBootstrapSession{}, fmt.Errorf("%w: only failed sessions can be retried", api.ErrTeamValidation)
	}
	s.mu.Lock()
	req, ok := s.sessionReq[sessionID]
	s.mu.Unlock()
	if !ok {
		return api.TeamBootstrapSession{}, fmt.Errorf("%w: bootstrap request no longer available", api.ErrTeamValidation)
	}
	s.patchSession(sessionID, func(sess *api.TeamBootstrapSession) {
		sess.Status = api.TeamSessionStarting
		sess.Error = ""
	})
	s.appendEvent(sessionID, "sys", "retry bootstrap "+sessionID)
	go s.runRetry(sessionID, req)
	return s.GetSession(sessionID)
}

type normalizedTeamReq struct {
	InstallationName      string
	Prefix                string
	ModelConfigurationID  string
	ModelConfigurationIDs []string
	Region                string
	MCP                   []agentapi.MCPServer
	Env                   map[string]string
}

func (s *TeamService) readInstallation() (installationapi.Profile, error) {
	if s.Installation == nil {
		return installationapi.Profile{}, installationapi.ErrInstallationMissing
	}
	return s.Installation.Installation()
}

func (s *TeamService) normalizeRequest(req api.TeamBootstrapRequest) (normalizedTeamReq, error) {
	installation, err := s.readInstallation()
	if err != nil {
		return normalizedTeamReq{}, err
	}
	prefix := strings.TrimSpace(req.Prefix)
	if prefix == "" {
		return normalizedTeamReq{}, fmt.Errorf("%w: prefix is required", api.ErrTeamValidation)
	}
	configuration, err := s.models.requireModelConfigurationSet(req.ModelConfigurationID, req.ModelConfigurationIDs)
	if err != nil {
		return normalizedTeamReq{}, fmt.Errorf("%w: %v", api.ErrTeamValidation, err)
	}
	mcp := req.MCP

	env := map[string]string{}
	for k, v := range req.Env {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		env[k] = v
	}
	return normalizedTeamReq{
		InstallationName:      installation.Name,
		Prefix:                prefix,
		ModelConfigurationID:  configuration.ID,
		ModelConfigurationIDs: append([]string(nil), req.ModelConfigurationIDs...),
		Region:                strings.TrimSpace(req.Region),
		MCP:                   mcp,
		Env:                   env,
	}, nil
}

func (s *TeamService) runBootstrap(sessionID string, req normalizedTeamReq) {
	fail := func(err error) {
		s.setStatus(sessionID, api.TeamSessionFailed, err.Error())
		s.appendEvent(sessionID, "err", err.Error())
	}

	s.appendEvent(sessionID, "sys", "preparing installation "+req.InstallationName)
	ws, err := s.readInstallation()
	if err != nil {
		fail(err)
		return
	}
	s.patchSession(sessionID, func(sess *api.TeamBootstrapSession) {
		sess.Status = api.TeamSessionRunning
	})
	s.addResource(sessionID, api.TeamResourceKindInstallation, ws.Name, "")
	s.appendEvent(sessionID, "ok", "installation ready: "+ws.Name)

	roles := s.Skills.Builtins().TeamTemplates()
	s.appendEvent(sessionID, "warn", fmt.Sprintf("provision %d engineers from templates (inherit mcp/env)", len(roles)))

	for _, role := range roles {
		name := EngineerDisplayName(req.Prefix, role.RoleLabelZH)
		s.appendEvent(sessionID, "sys", "create agent from template "+role.ID+": "+name)
		created, err := s.CreateAgentFromTemplate(CreateFromTemplateArgs{
			TemplateID:            role.ID,
			Name:                  name,
			ModelConfigurationID:  req.ModelConfigurationID,
			ModelConfigurationIDs: req.ModelConfigurationIDs,
			MCP:                   req.MCP,
			Env:                   req.Env,
			Region:                req.Region,
		})
		if err != nil {
			fail(err)
			return
		}
		s.addResource(sessionID, api.TeamResourceKindAgent, created.Name, "template "+role.ID)
		s.patchSession(sessionID, func(sess *api.TeamBootstrapSession) {
			sess.AgentNames = append(sess.AgentNames, created.Name)
		})
	}

	s.finishBootstrap(sessionID)
}

func (s *TeamService) runRetry(sessionID string, req normalizedTeamReq) {
	fail := func(err error) {
		s.setStatus(sessionID, api.TeamSessionFailed, err.Error())
		s.appendEvent(sessionID, "err", err.Error())
	}
	s.setStatus(sessionID, api.TeamSessionRunning, "")
	s.appendEvent(sessionID, "sys", "retry: continue engineer provision (skip existing)")

	for _, role := range s.Skills.Builtins().TeamTemplates() {
		name := EngineerDisplayName(req.Prefix, role.RoleLabelZH)
		s.appendEvent(sessionID, "sys", "create agent from template "+role.ID+": "+name)
		created, err := s.CreateAgentFromTemplate(CreateFromTemplateArgs{
			TemplateID:            role.ID,
			Name:                  name,
			ModelConfigurationID:  req.ModelConfigurationID,
			ModelConfigurationIDs: req.ModelConfigurationIDs,
			MCP:                   req.MCP,
			Env:                   req.Env,
			Region:                req.Region,
			SkipIfExists:          true,
		})
		if err != nil {
			fail(err)
			return
		}
		cur2, _ := s.GetSession(sessionID)
		hasAgent := false
		for _, n := range cur2.AgentNames {
			if n == created.Name {
				hasAgent = true
				break
			}
		}
		if !hasAgent {
			s.patchSession(sessionID, func(sess *api.TeamBootstrapSession) {
				sess.AgentNames = append(sess.AgentNames, created.Name)
			})
		}
		hasRes := false
		for _, r := range cur2.Resources {
			if r.Kind == api.TeamResourceKindAgent && r.Name == created.Name {
				hasRes = true
				break
			}
		}
		if !hasRes {
			s.addResource(sessionID, api.TeamResourceKindAgent, created.Name, "template "+role.ID+" · retry")
		} else {
			s.appendEvent(sessionID, "warn", "skip existing agent "+created.Name)
		}
	}

	s.finishBootstrap(sessionID)
}

func (s *TeamService) finishBootstrap(sessionID string) {
	s.appendEvent(sessionID, "ok", fmt.Sprintf("done: %d engineers", len(s.Skills.Builtins().TeamTemplates())))
	s.setStatus(sessionID, api.TeamSessionReady, "")
}

// CreateFromTemplateArgs is used by bootstrap.
type CreateFromTemplateArgs struct {
	TemplateID            string
	Name                  string
	ModelConfigurationID  string
	ModelConfigurationIDs []string
	MCP                   []agentapi.MCPServer
	Env                   map[string]string
	Region                string
	SkipIfExists          bool
}

// CreateAgentFromTemplate creates one engineer from an embedded template.
func (s *TeamService) CreateAgentFromTemplate(args CreateFromTemplateArgs) (agentapi.Agent, error) {
	role, ok := s.Skills.Builtins().TeamRoleByID(args.TemplateID)
	if !ok {
		return agentapi.Agent{}, fmt.Errorf("%w: unknown template %s", api.ErrTeamValidation, args.TemplateID)
	}
	name, err := profile.NormalizeAndValidateAgentName(args.Name)
	if err != nil {
		return agentapi.Agent{}, fmt.Errorf("%w: %v", api.ErrTeamValidation, err)
	}
	if existing, exists := s.Skills.Get(name); exists {
		if args.SkipIfExists {
			return existing, nil
		}
		return agentapi.Agent{}, fmt.Errorf("%w: %s", api.ErrTeamAgentConflict, name)
	}
	tmpl, err := s.Skills.Builtins().LoadTeamAgentTemplate(role.EmbedName, lang.Default)
	if err != nil {
		return agentapi.Agent{}, err
	}
	tmpl.Name = name
	configuration, err := s.models.requireModelConfigurationSet(args.ModelConfigurationID, args.ModelConfigurationIDs)
	if err != nil {
		return agentapi.Agent{}, err
	}
	backend := configuration.Backend
	tmpl.InheritModel = false
	tmpl.ModelBinding = &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: configuration.ID, ConfigurationIDs: append([]string(nil), args.ModelConfigurationIDs...)}
	tmpl.AcpBackend = clicatalog.Backend(backend)
	tmpl.Layout.ConfigRoot = profile.DefaultConfigRootForBackend(tmpl.AcpBackend)
	if strings.TrimSpace(tmpl.Layout.WorkspaceDir) == "" {
		tmpl.Layout.WorkspaceDir = profile.DefaultWorkspaceDir
	}

	// Merge env: template < request
	mergedEnv := map[string]string{}
	for k, v := range tmpl.Env {
		mergedEnv[k] = v
	}
	for k, v := range args.Env {
		k = strings.TrimSpace(k)
		if k != "" {
			mergedEnv[k] = v
		}
	}
	applyOnboardingAgentRegion(mergedEnv, string(backend), args.Region)
	tmpl.Env = envauth.StripTemplateSecrets(mergedEnv)

	// An explicitly empty selection disables all template servers.
	if args.MCP != nil {
		tmpl.MCP = args.MCP
	}

	if err := s.Skills.Save(tmpl); err != nil {
		return agentapi.Agent{}, err
	}
	return tmpl, nil
}

func (s *TeamService) appendEvent(id, kind, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		return
	}
	sess.Events = append(sess.Events, api.TeamBootstrapEvent{
		Kind: kind, Message: message, At: time.Now().UTC().Format(time.RFC3339),
	})
	sess.UpdatedAt = time.Now().UTC()
}

func (s *TeamService) addResource(id string, kind api.TeamResourceKind, name, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		return
	}
	sess.Resources = append(sess.Resources, api.TeamBootstrapResource{Kind: kind, Name: name, Detail: detail})
	sess.UpdatedAt = time.Now().UTC()
}

func (s *TeamService) setStatus(id string, status api.TeamSessionStatus, errMsg string) {
	s.patchSession(id, func(sess *api.TeamBootstrapSession) {
		sess.Status = status
		sess.Error = errMsg
	})
}

func (s *TeamService) patchSession(id string, fn func(*api.TeamBootstrapSession)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		return
	}
	fn(sess)
	sess.UpdatedAt = time.Now().UTC()
}
