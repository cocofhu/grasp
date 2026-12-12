package sandboxops

import (
	"fmt"
	"os"
	"strings"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/rs/zerolog/log"
)

// LaunchAgent contains the resolved Agent configuration for this preparation.
type LaunchAgent struct {
	Backend                  modelrouting.Backend
	ModelBinding             *modelrouting.Binding
	Env                      map[string]string
	CredentialBindings       map[string]*string
	Capabilities             *models.AgentCapabilities
	MCP                      []sandbox.MCPServerSpec
	ConfigRoot, WorkspaceDir string
}

type LaunchRequest struct {
	Profile, ThreadID, RunID, SharedToken, Name        string
	PlatformMCP                                        []sandbox.MCPServerSpec
	Agent                                              LaunchAgent
	Workflow                                           bool
	RunEnv                                             []models.EnvEntry
	Repos                                              []models.SessionRepo
	Language                                           lang.Tag
	Recovering                                         bool
	InitialChatModel                                   string
	InitialChatReasoningEffort, InitialChatServiceTier *string
	OnEnv                                              func(map[string]string)
}

// Launcher prepares the bundle and binding facts before a resident is started.
type Launcher struct {
	Env                  map[string]string
	CredentialReferences func() map[string]string
	CredentialKeys       func() map[string]struct{}
	SelectedCredential   envauth.SelectedCredentialFunc
	GitCredential        envauth.GitCredentialFunc
	Project              func(string) (name, email, credentialID string, ok bool)
	ModelBinding         func(string, *modelrouting.Binding) (modelrouting.Resolved, error)
	WorkDir              func(profile string) string
	SharedWorkDir        func() string
	InstallCodex         func(modelrouting.Backend, string, string, map[string]string) (string, string, error)
}

func (p Launcher) Prepare(in LaunchRequest) (*sandboxapi.PreparedLaunch, error) {
	agent := in.Agent
	specs := residentMCP(agent.MCP, agent.Env, p.CredentialReferences, in.PlatformMCP)

	track := newEnvTracker()
	backend, err := runtime.ParseBackend(string(agent.Backend))
	if err != nil {
		return nil, err
	}
	repos, repoCreds := runtime.CloneReposWithProjectAuth(in.Repos, nil, p.Project)
	gitCredentials, err := runtime.ResolveRepoCredentials(repoCreds, p.GitCredential)
	if err != nil {
		return nil, err
	}
	env, err := p.routeEnv(agent, backend, in.RunEnv, track)
	if err != nil {
		return nil, err
	}
	modelFingerprint := ModelBindingFingerprint(agent.Backend, agent.ModelBinding, env)
	workDir := p.WorkDir(in.Profile)
	sharedWorkDir := p.SharedWorkDir()
	codexLogin := runtime.CodexLoginFileFromEnv(backend, env)
	env, err = p.boundEnv(agent, backend, env, workDir, sharedWorkDir, track)
	if err != nil {
		return nil, err
	}
	home, err := buildResidentConfigHome(residentConfigHome{
		Backend:       backend,
		WorkDir:       workDir,
		SharedWorkDir: sharedWorkDir,
		Language:      in.Language,
		MCP:           specs,
		Workflow:      in.Workflow,
		Settings:      runtime.CodeBuddySettingsForEnv(backend, env),
	})
	if err != nil {
		return nil, fmt.Errorf("build cursor home: %w", err)
	}
	codexCredentialID, codexVersion, err := p.InstallCodex(backend, home, codexLogin, env)
	if err != nil {
		_ = os.RemoveAll(home)
		return nil, err
	}

	env["AGENT_PROVIDER"] = string(backend)
	configRoot := agent.ConfigRoot
	if backend == modelrouting.BackendCodex && strings.TrimSpace(configRoot) == "" {
		configRoot = runtime.CodexConfigRoot
	}
	env["CONFIG_ROOT"] = configRoot
	if backend == modelrouting.BackendCodex {
		env["CODEX_HOME"] = configRoot
	}
	env["GRASP_THREAD_ID"] = in.ThreadID
	env["GRASP_RUN_ID"] = in.RunID
	sandbox.ApplyPasswords(env, in.SharedToken)
	if in.Recovering {
		// The restored archive already holds the clones and their authors.
		repos = nil
	}
	sandbox.ApplyRepoEnv(env, repos)
	applyInitialChatSettings(env, in)
	track.mark(env, envauth.EnvSourceSystem)
	if in.OnEnv != nil {
		in.OnEnv(track.sources)
	}

	spec := sandbox.Spec{
		GitCredentials: gitCredentials,
		Name:           in.Name,
		Env:            env,
		ConfigHome:     home,
		ConfigRoot:     configRoot,
		WorkspaceDir:   agent.WorkspaceDir,
		Language:       in.Language,
	}

	return &sandboxapi.PreparedLaunch{
		Spec: spec, MCP: specs, Backend: backend, ModelFingerprint: modelFingerprint,
		CodexCredentialID: codexCredentialID, CodexVersion: codexVersion,
	}, nil
}

func (p Launcher) applyWorkflowEnvironment(dst map[string]string, entries []models.EnvEntry) {
	if len(entries) == 0 {
		return
	}
	var protected map[string]struct{}
	if p.CredentialKeys != nil {
		protected = p.CredentialKeys()
	}
	for _, entry := range entries {
		key := strings.TrimSpace(entry.Key)
		if _, reserved := protected[key]; reserved {
			continue
		}
		if key != "" && !envauth.IsDeniedRunSandboxEnvKey(key) {
			dst[key] = entry.Value
		}
	}
}

// routeEnv builds the sandbox environment from the platform and Agent values,
// credential bindings and the resolved model binding.
func (p Launcher) routeEnv(agent LaunchAgent, backend modelrouting.Backend, runEnv []models.EnvEntry, track *envTracker) (map[string]string, error) {
	agentEnv := envauth.StripSecretEnvKeys(agent.Env)
	env := map[string]string{}
	for k, v := range p.Env {
		if envauth.IsSecretEnvKey(k) {
			log.Warn().Str("key", k).Msg("dropped secret key from platform sandbox.env; configure it in workspace credentials")
			continue
		}
		env[k] = v
	}
	track.mark(env, envauth.EnvSourcePlatform)
	for k, v := range agentEnv {
		if strings.Contains(v, "GRASP_ARTIFACT") {
			continue
		}
		env[k] = v
	}
	track.mark(env, envauth.EnvSourceAgent)
	for k, v := range runtime.MergeEnvIntoTemplateVars(nil, agentEnv) {
		env[k] = v
	}
	p.applyWorkflowEnvironment(env, runEnv)
	track.mark(env, envauth.EnvSourceSystem)
	creds := map[string]string{}
	runtime.ApplyCredentialBindings(env, creds, agent.CredentialBindings, p.SelectedCredential)
	runtime.StripGitAuthorizationEnv(env, creds)
	track.mark(env, envauth.EnvSourceCredential)
	if err := runtime.ApplyModelBinding(env, string(backend), agent.ModelBinding, p.ModelBinding); err != nil {
		return nil, err
	}
	return env, nil
}

// boundEnv merges the tool authorization and preview settings into env.
func (p Launcher) boundEnv(agent LaunchAgent, backend modelrouting.Backend, env map[string]string, workDir, sharedWorkDir string, track *envTracker) (map[string]string, error) {
	merged, err := runtime.PrepareBoundAuth(backend, env, workDir, sharedWorkDir)
	if err != nil {
		return nil, err
	}
	track.mark(merged, envauth.EnvSourceCredential)
	runtime.ApplyPreviewEnv(merged, agent.Capabilities)
	track.mark(merged, envauth.EnvSourceSystem)
	return merged, nil
}

// ConfigHomeSettings recomputes the CodeBuddy settings.json overlay that
// Prepare writes for the same Agent. Other tools have no overlay.
func (p Launcher) ConfigHomeSettings(agent LaunchAgent, profile string, runEnv ...models.EnvEntry) (map[string]any, error) {
	backend, err := runtime.ParseBackend(string(agent.Backend))
	if err != nil {
		return nil, err
	}
	if backend != modelrouting.BackendCodeBuddy {
		return map[string]any{}, nil
	}
	track := newEnvTracker()
	env, err := p.routeEnv(agent, backend, runEnv, track)
	if err != nil {
		return nil, err
	}
	env, err = p.boundEnv(agent, backend, env, p.WorkDir(profile), p.SharedWorkDir(), track)
	if err != nil {
		return nil, err
	}
	return runtime.CodeBuddySettingsForEnv(backend, env), nil
}

func applyInitialChatSettings(env map[string]string, in LaunchRequest) {
	if initial := strings.TrimSpace(in.InitialChatModel); initial != "" {
		env[runtime.EnvInitialChatModel] = initial
	}
	if in.InitialChatReasoningEffort != nil {
		if effort := strings.TrimSpace(*in.InitialChatReasoningEffort); effort != "" {
			env[runtime.EnvACPBridgeReasoningEffort] = effort
		} else {
			delete(env, runtime.EnvACPBridgeReasoningEffort)
		}
	}
	if in.InitialChatServiceTier != nil {
		env[runtime.EnvACPBridgeServiceTier] = runtime.ServiceTierEnv(*in.InitialChatServiceTier)
	}
}
