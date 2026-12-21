package soloflow

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/project"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/rs/zerolog/log"
)

// ResidentStart tells the shared resident owner how to start an admitted guest.
type ResidentStart struct {
	ID                                     uint
	Name, Profile, SessionID, RunID, Token string
	Repos                                  []models.SessionRepo
	Agent                                  agentapi.Agent
	MCP                                    []sandbox.MCPServerSpec
	Language                               lang.Tag
	Model                                  string
	Effort, Tier                           *string
	OnEnv                                  func(map[string]string)
	OnReady                                func()
	OnFail                                 func(error)
}

// ResidentOpening admits one guest and attaches it to the Solo namespace.
type ResidentOpening struct {
	FindAgent     func(string) (agentapi.Agent, bool)
	Effective     func(agentapi.Agent) agentapi.Agent
	Select        func(agentapi.Agent, string) (agentapi.Agent, error)
	Bindings      func(agentapi.Agent, []models.SessionRepo) (string, string, error)
	ArtifactRunID func(string) string
	WorkflowToken func(context.Context, string) (string, error)
	MCPEndpoint   func() string
	RepositoryURL func([]models.SessionRepo) string
	TrackLaunch   func(context.Context, string) (context.Context, func(), error)
	// Admit reserves row, or returns a previously admitted workflow resident.
	Admit    func(row *sandboxrecord.Resident, workflow bool, bind func(context.Context, uint) error) (*sandboxrecord.Resident, error)
	Activate func(string, *models.AgentCapabilities, lang.Tag)
	Start    func(context.Context, ResidentStart)
}

// Open creates a resident sandbox for a Solo session. It returns
// the "creating" row immediately; the container starts in the background and
// OnReady / OnFail report the outcome.
func (s ResidentOpening) Open(ctx context.Context, opts SoloSandboxOptions) (*sandboxrecord.Resident, error) {
	profile := strings.TrimSpace(opts.Profile)
	sessionID := strings.TrimSpace(opts.SessionID)
	if profile == "" || sessionID == "" {
		return nil, fmt.Errorf("profile and sessionID are required")
	}
	agent, ok := s.FindAgent(profile)
	if !ok {
		return nil, fmt.Errorf("agent %q not found", profile)
	}
	agent = s.Effective(agent)
	if selected := strings.TrimSpace(opts.InitialConfigurationID); selected != "" {
		var err error
		agent, err = s.Select(agent, selected)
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
	modelFingerprint, gitFingerprint, err := s.Bindings(agent, snapshots)
	if err != nil {
		return nil, err
	}

	runID := s.ArtifactRunID(sessionID)
	token := mcp.NewToken()
	name := sandbox.NewContainerName()
	if opts.RunID != "" {
		runID = opts.RunID
		key := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", sessionID, opts.Restart)))
		name = fmt.Sprintf("workflow-%x", key[:12])
		token, err = s.WorkflowToken(ctx, runID)
		if err != nil {
			return nil, err
		}
	}
	platformSpecs := append([]sandbox.MCPServerSpec{}, PlatformMCP(s.MCPEndpoint(), &sandboxrecord.Resident{RunID: runID, Token: token})...)
	row := &sandboxrecord.Resident{
		ModelBindingFingerprint: modelFingerprint, GitBindingsFingerprint: gitFingerprint,
		Name: name, Profile: profile, Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusCreating,
		RecoveryPhase: models.SandboxRecoveryPhasePreparing,
		RunID:         runID, Token: token, ThreadID: sessionID, RepoURL: s.RepositoryURL(snapshots), Repos: snapshots,
	}
	// Publish ownership before admission. Only a new reservation transfers
	// that ownership to the background worker.
	worker, release, err := s.TrackLaunch(ctx, name)
	if err != nil {
		return nil, err
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	prior, err := s.Admit(row, opts.RunID != "", opts.Bind)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		// A previous admission owns this reservation. A stale opener must
		// neither launch it again nor release it on a binding conflict.
		if opts.Bind != nil {
			if err := opts.Bind(ctx, prior.ID); err != nil {
				return nil, err
			}
		}
		return prior, nil
	}
	s.Activate(runID, agent.Capabilities, opts.Language)
	start := ResidentStart{
		ID: row.ID, Name: name, Profile: profile, SessionID: sessionID, RunID: runID, Token: token,
		Repos: snapshots, Agent: agent, MCP: platformSpecs, OnEnv: opts.OnEnv,
		Language: opts.Language, Model: strings.TrimSpace(opts.InitialModelID),
		Effort: &opts.ReasoningEffort, Tier: &opts.ServiceTier,
	}
	id := row.ID
	// A completion callback can immediately retry cleanup. Release the
	// shared launch registration before exposing either terminal result.
	done := sync.OnceFunc(release)
	if opts.OnReady != nil {
		start.OnReady = func() {
			done()
			opts.OnReady(id)
		}
	}
	if opts.OnFail != nil {
		start.OnFail = func(err error) {
			done()
			opts.OnFail(id, err)
		}
	}
	log.Info().Str("name", name).Str("profile", profile).Str("session", sessionID).
		Int("repos", len(snapshots)).Uint("id", id).Msg("solo sandbox creating")
	go func() {
		defer done()
		s.Start(worker, start)
	}()
	release = nil
	return row, nil
}
