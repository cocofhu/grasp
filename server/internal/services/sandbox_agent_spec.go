package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solodiag"
	"github.com/rs/zerolog/log"
)

// preparedAgentContainer is a reusable runtime bundle. Its host config home is
// retained until the live sandbox is replaced or destroyed, so a failed route
// change can put the previous configuration back without touching the workspace.
type preparedAgentContainer struct {
	spec             sandbox.Spec
	specs            []sandbox.MCPServerSpec
	backend          runtime.AcpBackend
	modelFingerprint string
	// codexCredentialID and codexVersion identify the installed Codex login
	// copy; empty when the platform does not manage the login.
	codexCredentialID string
	codexVersion      string
	boundSecrets      []string
}

func (s *SandboxService) prepareAgentContainer(profile, threadID, runID, sharedToken, name string, platformSpecs []sandbox.MCPServerSpec, agent Agent, extra agentContainerExtra) (*preparedAgentContainer, error) {
	vars := map[string]string{}
	if extra.LaunchKind == "test" {
		vars = s.mcpVars(runID, sharedToken)
	}
	agentEnv := envauth.StripSecretEnvKeys(agent.Env)
	vars = runtime.MergeEnvIntoTemplateVars(vars, agentEnv)
	mcpVars := vars
	if s.credentialReferences != nil {
		// Credential references are scoped to user-authored MCP templates. Keep
		// them out of vars so the ordinary sandbox environment never receives
		// these values as global keys.
		mcpVars = runtime.MergeEnvIntoTemplateVars(s.credentialReferences(), vars)
	}
	specs := filterAgentPlatformMCP(resolveAgentMCP(agent.MCP, mcpVars))
	specs = append(specs, platformSpecs...)
	specs = dedupeMCPByName(specs)

	track := newEnvTracker()
	env := map[string]string{}
	for k, v := range s.env {
		if envauth.IsSecretEnvKey(k) {
			log.Warn().Str("key", k).Msg("dropped secret key from platform sandbox.env; configure it in workspace credentials")
			continue
		}
		env[k] = v
	}
	track.mark(env, EnvSourcePlatform)
	for k, v := range agentEnv {
		if strings.Contains(v, "GRASP_ARTIFACT") {
			continue
		}
		env[k] = v
	}
	track.mark(env, EnvSourceAgent)
	for k, v := range vars {
		env[k] = v
	}
	track.mark(env, EnvSourceSystem)
	creds := map[string]string{}
	backend, err := runtime.ParseBackend(agent.AcpBackend)
	if err != nil {
		return nil, err
	}
	runtime.ApplyCredentialBindings(env, creds, agent.CredentialBindings, s.selectedCredential)
	runtime.StripGitAuthorizationEnv(env, creds)
	repos, repoCreds := s.repoGit(extra.Repos)
	gitCredentials, err := runtime.ResolveRepoCredentials(repoCreds, s.gitCredential)
	if err != nil {
		return nil, err
	}
	track.mark(env, EnvSourceCredential)
	if err := runtime.ApplyModelBinding(env, string(backend), agent.ModelBinding, s.modelBinding); err != nil {
		return nil, err
	}
	modelFingerprint := modelBindingFingerprint(agent, env)
	workDir := s.skills.WorkDir(profile)
	sharedWorkDir := ""
	if s.shared != nil {
		sharedWorkDir = s.shared.WorkDir()
	}
	codexLogin := runtime.CodexLoginFileFromEnv(backend, env)
	merged, err := runtime.PrepareBoundAuth(backend, env, workDir, sharedWorkDir)
	if err != nil {
		return nil, err
	}
	env = merged
	track.mark(env, EnvSourceCredential)
	if extra.LaunchKind == "solo" {
		runtime.ApplyPreviewEnv(env, agent.Capabilities)
		track.mark(env, EnvSourceSystem)
	}
	home, err := sandbox.BuildConfigHome(sandbox.ConfigHomeSpec{
		BaseWorkDirSrc:   sharedWorkDir,
		WorkDirSrc:       s.skills.WorkDir(profile),
		IncludeGraspTool: false,
		MCP:              specs,
		OpenCode:         backend == runtime.BackendOpenCode,
		Codex:            backend == runtime.BackendCodex,
		DeepSeekHarness:  backend == runtime.BackendDeepSeekHarness,
		Settings:         runtime.CodeBuddySettingsForEnv(backend, env),
	})
	if err != nil {
		return nil, fmt.Errorf("build cursor home: %w", err)
	}
	codexCredentialID, codexVersion, err := s.installCodexLogin(backend, home, codexLogin, env)
	if err != nil {
		_ = os.RemoveAll(home)
		return nil, err
	}

	env["AGENT_PROVIDER"] = string(backend)
	configRoot := agent.Layout.ConfigRoot
	if backend == runtime.BackendCodex && strings.TrimSpace(configRoot) == "" {
		configRoot = runtime.CodexConfigRoot
	}
	env["CONFIG_ROOT"] = configRoot
	if backend == runtime.BackendCodex {
		env["CODEX_HOME"] = configRoot
	}
	env["GRASP_THREAD_ID"] = threadID
	env["GRASP_RUN_ID"] = runID
	sandbox.ApplyPasswords(env, sharedToken)
	if extra.Recovering {
		// The restored archive already holds the clones and their authors.
		repos = nil
	}
	sandbox.ApplyRepoEnv(env, repos)
	if initial := strings.TrimSpace(extra.InitialChatModel); initial != "" {
		env[runtime.EnvInitialChatModel] = initial
	}
	if extra.InitialChatReasoningEffort != nil {
		if effort := strings.TrimSpace(*extra.InitialChatReasoningEffort); effort != "" {
			env[runtime.EnvACPBridgeReasoningEffort] = effort
		} else {
			delete(env, runtime.EnvACPBridgeReasoningEffort)
		}
	}
	if extra.InitialChatServiceTier != nil {
		env[runtime.EnvACPBridgeServiceTier] = runtime.ServiceTierEnv(*extra.InitialChatServiceTier)
	}
	track.mark(env, EnvSourceSystem)
	if extra.OnEnv != nil {
		extra.OnEnv(track.sources)
	}

	spec := sandbox.Spec{
		GitCredentials: gitCredentials,
		Name:           name,
		Env:            env,
		ConfigHome:     home,
		ConfigRoot:     configRoot,
		WorkspaceDir:   agent.Layout.WorkspaceDir,
	}

	var bound []string
	if extra.Resident {
		for key, value := range creds {
			if env[key] == value {
				bound = append(bound, value)
			}
		}
		for _, mcpSpec := range specs {
			for key, value := range mcpSpec.Env {
				if solodiag.SensitiveKey(key) {
					bound = append(bound, value)
				}
			}
			for key, value := range mcpSpec.Headers {
				if solodiag.SensitiveKey(key) {
					bound = append(bound, value)
				}
			}
		}
		if backend == runtime.BackendCodex {
			if installed, err := os.ReadFile(filepath.Join(home, runtime.CodexAuthFileName)); err == nil {
				bound = append(bound, diagnosticCodexSecrets(installed)...)
			}
		}
	}
	return &preparedAgentContainer{spec: spec, specs: specs, backend: backend, modelFingerprint: modelFingerprint, codexCredentialID: codexCredentialID, codexVersion: codexVersion, boundSecrets: bound}, nil
}
