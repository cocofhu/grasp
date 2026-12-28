// Package device defines the GitHub and Codex device authorization contracts.
package device

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api"
)

// GitHubDeviceFlow starts, polls, and cancels a GitHub device login.
type GitHubDeviceFlow interface {
	Cancel(ctx context.Context, owner string, sessionID string) error
	Enabled() bool
	Poll(ctx context.Context, owner string, sessionID string) (GitHubDevicePoll, error)
	Start(ctx context.Context, owner string, name string, credentialID string) (GitHubDeviceStart, error)
}

// CodexDeviceFlow starts, polls, and cancels a Codex device login.
type CodexDeviceFlow interface {
	Cancel(ctx context.Context, owner string, sessionID string) error
	Poll(ctx context.Context, owner string, sessionID string) (CodexDevicePoll, error)
	Start(ctx context.Context, owner string, name string, credentialID string) (CodexDeviceStart, error)
}

// GitHubDeviceScopes is the fixed OAuth scope set requested by the device flow.
const GitHubDeviceScopes = "repo read:org workflow"

// GitHubDeviceHost is the only Git host the device flow signs in to.
const GitHubDeviceHost = "https://github.com"

var (
	// ErrGitHubDeviceFlowDisabled means no OAuth client ID is configured.
	ErrGitHubDeviceFlowDisabled = errors.New("GitHub sign-in is not configured")
	// ErrGitHubDeviceSessionNotFound covers unknown, finished and foreign sessions.
	ErrGitHubDeviceSessionNotFound = errors.New("GitHub sign-in session not found")
	// ErrGitHubDeviceTarget rejects re-login onto a credential that is not a
	// current github.com GitHub token.
	ErrGitHubDeviceTarget = errors.New("only a github.com GitHub credential can be signed in again")
)

// GitHubAPIError is an OAuth error reported by GitHub (for example
// device_flow_disabled or incorrect_client_credentials).
type GitHubAPIError struct {
	Code        string
	Description string
}

func (e *GitHubAPIError) Error() string {
	if e.Description != "" {
		return "GitHub: " + e.Code + ": " + e.Description
	}
	return "GitHub: " + e.Code
}

// GitHubDeviceStart is what the browser may see of a new session. The
// device_code stays on the server.
type GitHubDeviceStart struct {
	SessionID       string `json:"sessionId"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

// GitHubDevicePoll is one poll outcome. Credential carries only the masked view.
type GitHubDevicePoll struct {
	Status       GitHubDeviceStatus  `json:"status"`
	Interval     int                 `json:"interval,omitempty"`
	ExpiresIn    int                 `json:"expiresIn,omitempty"`
	Credential   *api.CredentialView `json:"credential,omitempty"`
	GitHubLogin  string              `json:"githubLogin,omitempty"`
	Scopes       []string            `json:"scopes,omitempty"`
	ScopeWarning bool                `json:"scopeWarning,omitempty"`
	Error        DeviceLoginError    `json:"error,omitempty"`
	Alias        string              `json:"alias,omitempty"`
	// Updated is true when an existing credential received the new token.
	Updated bool `json:"updated,omitempty"`
}

var (
	// ErrCodexDeviceSessionNotFound covers unknown, finished and foreign sessions.
	ErrCodexDeviceSessionNotFound = errors.New("Codex sign-in session not found")
	// ErrCodexDeviceTarget rejects re-login onto a credential that is not a
	// current installation Codex login.
	ErrCodexDeviceTarget = errors.New("only a Codex ChatGPT login credential can be signed in again")
	// ErrCodexDeviceNotEnabled means the account cannot use device-code sign-in.
	ErrCodexDeviceNotEnabled = errors.New("device-code sign-in is not enabled for this ChatGPT account; enable it in ChatGPT security settings or paste ~/.codex/auth.json")
)

// CodexDeviceStart is what the browser may see of a new session; the device
// auth ID stays on the server.
type CodexDeviceStart struct {
	SessionID       string `json:"sessionId"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

// CodexDevicePoll is one poll outcome. Credential carries only the masked view.
type CodexDevicePoll struct {
	Status     CodexDeviceStatus   `json:"status"`
	Interval   int                 `json:"interval,omitempty"`
	ExpiresIn  int                 `json:"expiresIn,omitempty"`
	Credential *api.CredentialView `json:"credential,omitempty"`
	Email      string              `json:"email,omitempty"`
	Error      DeviceLoginError    `json:"error,omitempty"`
	Alias      string              `json:"alias,omitempty"`
	// Updated is true when an existing credential received the new login.
	Updated bool `json:"updated,omitempty"`
}
