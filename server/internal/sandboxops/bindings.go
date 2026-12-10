package sandboxops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Fingerprints retain no secret material. They let long-lived sessions refuse
// another turn when the selected authorization or model route has changed.
func ModelBindingFingerprint(backend modelrouting.Backend, binding *modelrouting.Binding, env map[string]string) string {
	if binding == nil {
		return ""
	}
	secret := env[runtime.EnvModelAPIKey] + env[runtime.CredentialEnvKeyForBackend(string(backend))]
	if runtime.NormalizeBackend(string(backend)) == modelrouting.BackendCodex && env[runtime.EnvModelConnection] == "" && env[runtime.EnvModelCredentialID] != "" {
		// The hub aligns this credential's login before every turn, including
		// platform renewals and user re-logins. Its rotating tokens are not a
		// route change. Resolution still rejects revoked/cleared credentials,
		// and the credential ID, model and configuration remain fingerprinted.
		secret = ""
	}
	data, _ := json.Marshal(struct {
		Backend    modelrouting.Backend  `json:"backend"`
		Binding    *modelrouting.Binding `json:"binding"`
		Connection string                `json:"connection"`
		Credential string                `json:"credential"`
		Model      string                `json:"model"`
		Catalog    string                `json:"catalog"`
		Secret     string                `json:"secret"`
	}{backend, binding, env[runtime.EnvModelConnection], env[runtime.EnvModelCredentialID], env[runtime.EnvACPBridgeModel],
		env[runtime.EnvConfiguredModels],
		secret})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (p Launcher) CurrentBindings(agent LaunchAgent, repos []models.SessionRepo) (model, git string, err error) {
	_, repoCreds := runtime.CloneReposWithProjectAuth(repos, nil, p.Project)
	credentials, err := runtime.ResolveRepoCredentials(repoCreds, p.GitCredential)
	if err != nil {
		return "", "", err
	}
	env := map[string]string{}
	if err := runtime.ApplyModelBinding(env, string(agent.Backend), agent.ModelBinding, p.ModelBinding); err != nil {
		return "", "", err
	}
	return ModelBindingFingerprint(agent.Backend, agent.ModelBinding, env), sandbox.SpecFingerprint(sandbox.Spec{GitCredentials: credentials}), nil
}
