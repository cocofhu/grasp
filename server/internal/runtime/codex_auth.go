package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/codexoauth"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	// CodexConfigRoot is the sandbox Codex home. The login file is auth.json
	// inside that directory.
	CodexConfigRoot = "/root/.codex"
	// CodexAuthFileName is the file Codex CLI reads for a ChatGPT login.
	CodexAuthFileName = "auth.json"
)

var (
	ErrCodexLoginFileEmpty          = codexoauth.ErrCodexLoginFileEmpty
	ErrCodexLoginFileAPIKey         = codexoauth.ErrCodexLoginFileAPIKey
	ErrCodexLoginFileInvalid        = codexoauth.ErrCodexLoginFileInvalid
	ErrCodexLoginFileNoRefreshToken = codexoauth.ErrCodexLoginFileNoRefreshToken
	// ErrCodexLoginFileMissing is returned before the CLI starts when the installation
	// has no Codex login file.
	ErrCodexLoginFileMissing = prompts.NewError(prompts.RuntimeCodexLoginMissing, nil)
	// ErrCodexLoginRejected marks a turn whose Codex login was refused
	// and could not be renewed by the platform. Retrying cannot help until the
	// user signs in again, so callers must not auto-retry it.
	ErrCodexLoginRejected = codexoauth.ErrLoginRejected
)

// CodexLoginRejected is ErrCodexLoginRejected followed by the failure that
// says why, when there is one.
func CodexLoginRejected(detail error) error {
	if detail == nil {
		return ErrCodexLoginRejected
	}
	return prompts.NewError(prompts.RuntimeCodexLoginRejectedDetail, prompts.Args{"Login": ErrCodexLoginRejected, "Detail": detail})
}

// ValidateCodexLoginFile validates a platform-managed Codex login.
func ValidateCodexLoginFile(raw string) error { return codexoauth.ValidateLoginFile(raw) }

// CodexLoginFileFromEnv returns the credential body when backend is Codex.
// The caller must read it before mergeAuthEnv strips the key from the sandbox env.
func CodexLoginFileFromEnv(backend clicatalog.Backend, env map[string]string) string {
	if NormalizeBackend(string(backend)) != clicatalog.BackendCodex || env == nil {
		return ""
	}
	return env[envauth.EnvCodexAuthFile]
}

// CodexAuthPath is the in-sandbox path of auth.json for a config root.
func CodexAuthPath(configRoot string) string {
	root := strings.TrimSpace(configRoot)
	if root == "" {
		root = CodexConfigRoot
	}
	return strings.TrimRight(root, "/") + "/" + CodexAuthFileName
}

// InstallCodexLoginFile writes the login file into the host config-home tree
// so the inject bundle places it at {configRoot}/auth.json. Other backends are
// a no-op. The body is not logged.
func InstallCodexLoginFile(backend clicatalog.Backend, home, body string) error {
	if NormalizeBackend(string(backend)) != clicatalog.BackendCodex {
		return nil
	}
	if strings.TrimSpace(body) == "" {
		return ErrCodexLoginFileMissing
	}
	if strings.TrimSpace(home) == "" {
		return ErrCodexLoginFileMissing
	}
	path := filepath.Join(home, CodexAuthFileName)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return err
	}
	return nil
}

// codexPrepareTimeout bounds a refresh run while a sandbox is being prepared.
var codexPrepareTimeout = 45 * time.Second

// InstallCodexLoginCopy writes the sandbox copy (no refresh token) of the
// bound installation Codex login into home, renewing a login close to expiry
// first. It returns the credential and copy version to register with hub, or
// empty strings when the platform does not manage this login (another backend,
// a Responses connection, or no login).
func InstallCodexLoginCopy(ctx context.Context, hub *CodexLoginHub, backend clicatalog.Backend, home, body string, env map[string]string) (credentialID, version string, err error) {
	if NormalizeBackend(string(backend)) != clicatalog.BackendCodex || env[EnvModelConnection] != "" || strings.TrimSpace(body) == "" {
		return "", "", InstallBoundCodexLoginFile(backend, home, body, env)
	}
	credentialID = CodexLoginCredentialID(env)
	ctx, cancel := context.WithTimeout(ctx, codexPrepareTimeout)
	defer cancel()
	sandboxCopy, version, err := hub.Prepare(ctx, credentialID, body)
	if err != nil {
		return "", "", err
	}
	if err := InstallCodexLoginFile(backend, home, sandboxCopy); err != nil {
		return "", "", err
	}
	return credentialID, version, nil
}

// CodexLoginCredentialForBinding is the installation Codex login a reattached
// sandbox runs on, or "" when the binding does not use one.
func CodexLoginCredentialForBinding(backend clicatalog.Backend, binding *modelrouting.AgentBinding, resolve ModelBindingResolver) string {
	if NormalizeBackend(string(backend)) != clicatalog.BackendCodex || binding == nil {
		return ""
	}
	env := map[string]string{}
	if err := ApplyModelBinding(env, string(backend), binding, resolve); err != nil {
		return ""
	}
	if env[EnvModelConnection] != "" || strings.TrimSpace(CodexLoginFileFromEnv(backend, env)) == "" {
		return ""
	}
	return CodexLoginCredentialID(env)
}

// mergeCodexAuthEnv drops the login-file slot and any API-key env that would
// otherwise authenticate Codex. A missing file fails before the CLI starts.
func mergeCodexAuthEnv(out map[string]string, requireAuth bool) (map[string]string, error) {
	file := out[envauth.EnvCodexAuthFile]
	delete(out, envauth.EnvCodexAuthFile)
	delete(out, "OPENAI_API_KEY")
	delete(out, "CODEX_API_KEY")
	delete(out, "ACP_CODEX_API_KEY")
	if strings.TrimSpace(file) == "" && requireAuth {
		return out, ErrCodexLoginFileMissing
	}
	return out, nil
}

// IsCodexAuthRejectionText classifies the error text used by Codex callers.
func IsCodexAuthRejectionText(text string) bool {
	return codexoauth.IsAuthRejectionText(text)
}

// codexFailureEvent is a turn that ended in failure. Narration, thoughts, and
// tool output are not login failures even when they mention a refresh token.
func codexFailureEvent(ev models.AcpEvent) bool {
	return ev.Kind == models.AcpKindTurnEnd && strings.EqualFold(strings.TrimSpace(string(ev.Status)), string(models.ToolCallStatusFailed))
}

// CodexAuthRejected reports whether the run error or a failed turn says the
// login was refused or could not be refreshed. Tool output and ordinary
// message text are ignored.
func CodexAuthRejected(err error, events []models.AcpEvent) bool {
	if err != nil && IsCodexAuthRejectionText(err.Error()) {
		return true
	}
	for _, ev := range events {
		if !codexFailureEvent(ev) {
			continue
		}
		if IsCodexAuthRejectionText(ev.Text) || IsCodexAuthRejectionText(ev.Title) {
			return true
		}
	}
	return false
}

// CodexTurnAuthRejected is CodexAuthRejected for a live sandbox turn, using
// the CLI error body (ChatResult.ErrorText) rather than narration or tool output.
func CodexTurnAuthRejected(err error, errorText string, failed bool) bool {
	events := []models.AcpEvent(nil)
	if failed || strings.TrimSpace(errorText) != "" {
		events = []models.AcpEvent{{
			Kind:   models.AcpKindTurnEnd,
			Status: models.ToolCallStatusFailed,
			Text:   errorText,
		}}
	}
	return CodexAuthRejected(err, events)
}
