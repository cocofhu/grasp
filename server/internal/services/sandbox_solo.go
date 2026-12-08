package services

import (
	"context"
	"fmt"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/project"
	projectapi "github.com/cocofhu/grasp/internal/project/api"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
)

// SoloSandboxOpts configures OpenSoloSandbox.
type SoloSandboxOpts struct {
	Profile   string
	SessionID string
	Language  lang.Tag // SoloSession's frozen Agent language.
	// Repos is the frozen snapshot, in clone order. Empty starts an empty workspace.
	Repos []models.SessionRepo
	// Project and Branch remain for callers that still open a single repository.
	Project                *projectapi.Project
	Branch                 string
	InitialModelID         string
	InitialConfigurationID string
	ReasoningEffort        string
	ServiceTier            string
	OnEnv                  func(sources map[string]string)
	OnReady                func(sandboxID uint)
	OnFail                 func(sandboxID uint, err error)
	// Restore replaces the repository clone with a stopped workspace archive.
}

// OpenSoloSandbox creates a resident sandbox for a Solo session. It returns
// the "creating" row immediately; the container starts in the background and
// OnReady / OnFail report the outcome.
func (s *SandboxService) OpenSoloSandbox(ctx context.Context, opts SoloSandboxOpts) (*sandboxapi.Resident, error) {
	profile := strings.TrimSpace(opts.Profile)
	sessionID := strings.TrimSpace(opts.SessionID)
	if profile == "" || sessionID == "" {
		return nil, fmt.Errorf("profile and sessionID are required")
	}
	agent, ok := s.skills.Get(profile)
	if !ok {
		return nil, fmt.Errorf("agent %q not found", profile)
	}
	agent = s.effectiveAgent(agent)
	if selected := strings.TrimSpace(opts.InitialConfigurationID); selected != "" {
		var err error
		agent, err = visitmodel.SelectConfiguration(s.db, agent, selected)
		if err != nil {
			return nil, err
		}
	} else if agent.ModelBinding != nil {
		agent.ModelBinding = &modelrouting.Binding{Kind: modelrouting.BindingConfiguration, ConfigurationID: agent.ModelBinding.ConfigurationID}
	}
	snapshots := opts.Repos
	if len(snapshots) == 0 && opts.Project != nil {
		snapshots = []models.SessionRepo{project.FromProject(opts.Project, opts.Branch, 0)}
	}
	modelFingerprint, gitFingerprint, err := s.currentBindingFingerprints(agent, snapshots)
	if err != nil {
		return nil, err
	}

	runID := models.SoloArtifactRunPrefix + sanitizeID(sessionID) + "-" + randID()
	token := mcp.NewToken()
	platformSpecs := []sandbox.MCPServerSpec{}
	if base := strings.TrimRight(config.ResolveMCPAdvertise(s.mcpEndpoint), "/"); base != "" {
		platformSpecs = append(platformSpecs, sandbox.MCPServerSpec{
			Name:    agentcatalog.GraspToolMCP,
			URL:     base + "/mcp/runs/" + url.PathEscape(runID),
			Headers: map[string]string{"Authorization": "Bearer " + token},
		})
	}
	name := sandbox.NewContainerName()
	row := &sandboxapi.Resident{
		ModelBindingFingerprint: modelFingerprint, GitBindingsFingerprint: gitFingerprint,
		Name: name, Profile: profile, Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating,
		RunID: runID, Token: token, ThreadID: sessionID, RepoURL: firstRepoURL(snapshots), Repos: snapshots,
	}
	if err := s.createSandboxRow(row); err != nil {
		return nil, err
	}
	if s.soloScope != nil {
		s.soloScope.ActivateSolo(runID, agent.Capabilities.Clone(), opts.Language)
	}
	extra := agentContainerExtra{Repos: snapshots, Language: opts.Language, Resident: true, OnEnv: opts.OnEnv, InitialChatModel: strings.TrimSpace(opts.InitialModelID), InitialChatReasoningEffort: &opts.ReasoningEffort, InitialChatServiceTier: &opts.ServiceTier}
	id := row.ID
	if opts.OnReady != nil {
		extra.OnReady = func() { opts.OnReady(id) }
	}
	if opts.OnFail != nil {
		extra.OnFail = func(err error) { opts.OnFail(id, err) }
	}
	log.Info().Str("name", name).Str("profile", profile).Str("session", sessionID).
		Int("repos", len(snapshots)).Uint("id", id).Msg("solo sandbox creating")
	go s.startAgentContainer(id, name, profile, sessionID, runID, token, platformSpecs, agent, extra)
	return row, nil
}
