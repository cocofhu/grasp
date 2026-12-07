package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Fingerprints retain no secret material. They let long-lived sessions refuse
// another turn when the selected authorization or model route has changed.
func modelBindingFingerprint(agent Agent, env map[string]string) string {
	if agent.ModelBinding == nil {
		return ""
	}
	secret := env[runtime.EnvModelAPIKey] + env[runtime.CredentialEnvKeyForBackend(string(agent.AcpBackend))]
	if runtime.NormalizeBackend(string(agent.AcpBackend)) == models.AcpBackendCodex && env[runtime.EnvModelConnection] == "" && env[runtime.EnvModelCredentialID] != "" {
		// The hub aligns this credential's login before every turn, including
		// platform renewals and user re-logins. Its rotating tokens are not a
		// route change. Resolution still rejects revoked/cleared credentials,
		// and the credential ID, model and configuration remain fingerprinted.
		secret = ""
	}
	data, _ := json.Marshal(struct {
		Backend    models.AcpBackend     `json:"backend"`
		Binding    *modelrouting.Binding `json:"binding"`
		Connection string                `json:"connection"`
		Credential string                `json:"credential"`
		Model      string                `json:"model"`
		Catalog    string                `json:"catalog"`
		Secret     string                `json:"secret"`
	}{agent.AcpBackend, agent.ModelBinding, env[runtime.EnvModelConnection], env[runtime.EnvModelCredentialID], env[runtime.EnvACPBridgeModel],
		env[runtime.EnvConfiguredModels],
		secret})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func gitBindingsFingerprint(credentials []sandbox.GitCredential) string {
	return sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: credentials})
}

// repoGit is the clone list of repos with each repository's current commit
// author and credential.
func (s *SandboxService) repoGit(repos []models.SessionRepo) ([]sandbox.RepoSpec, []runtime.RepoCredential) {
	return runtime.CloneRepos(repos, nil, s.project)
}

type sandboxBindings struct {
	model, git string
}

func (s *SandboxService) currentBindingFingerprints(agent Agent, repos []models.SessionRepo) (model, git string, err error) {
	bindings, err := s.currentSandboxBindings(agent, repos)
	return bindings.model, bindings.git, err
}

func (s *SandboxService) currentSandboxBindings(agent Agent, repos []models.SessionRepo) (sandboxBindings, error) {
	if agent.ModelBinding == nil || agent.ModelBinding.Kind != models.ModelBindingConfiguration || strings.TrimSpace(agent.ModelBinding.ConfigurationID) == "" {
		return sandboxBindings{}, errNoModelConfiguration
	}
	_, repoCreds := s.repoGit(repos)
	credentials, err := runtime.ResolveRepoCredentials(repoCreds, s.gitCredential)
	if err != nil {
		return sandboxBindings{}, err
	}
	env := map[string]string{}
	if err := runtime.ApplyModelBinding(env, string(agent.AcpBackend), agent.ModelBinding, s.modelBinding); err != nil {
		return sandboxBindings{}, err
	}
	return sandboxBindings{model: modelBindingFingerprint(agent, env), git: gitBindingsFingerprint(credentials)}, nil
}

func checkAppliedBindings(bindings sandboxBindings, row *models.Sandbox, live *liveSandbox) error {
	appliedModel, appliedGit := "", ""
	if live != nil {
		appliedModel, appliedGit = live.modelBindingFingerprint, live.gitBindingsFingerprint
	}
	if row != nil {
		if row.ModelBindingFingerprint != "" {
			appliedModel = row.ModelBindingFingerprint
		}
		if row.GitBindingsFingerprint != "" {
			appliedGit = row.GitBindingsFingerprint
		}
	}
	if bindings.model != appliedModel {
		return errStaleModelBinding
	}
	if bindings.git != appliedGit {
		return errStaleRepoBinding
	}
	return nil
}
