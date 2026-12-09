package ports

import (
	"context"

	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/api/device"
	identityapi "github.com/cocofhu/grasp/internal/identity/api"
	"github.com/gin-gonic/gin"
)

// Authentication serves identity middleware, account routes, and session checks.
type Authentication interface {
	AuthenticationSessions
	AuthenticationAccounts
	AuthenticationSetup
}

// AuthenticationSessions serves session checks and login routes.
type AuthenticationSessions interface {
	APIMiddleware() gin.HandlerFunc
	IsAdmin(ctx context.Context, username string) bool
	LoginHandler(c *gin.Context)
	LogoutHandler(c *gin.Context)
	MeHandler(c *gin.Context)
	RequireSession(c *gin.Context) (*identityapi.Session, bool)
	SandboxRedirectMiddleware() gin.HandlerFunc
}

// AuthenticationAccounts serves account and password management.
type AuthenticationAccounts interface {
	ChangePasswordHandler(c *gin.Context)
	CreateAccountHandler(c *gin.Context)
	ListAccountsHandler(c *gin.Context)
	ResetPasswordHandler(c *gin.Context)
	UpdateAccountHandler(c *gin.Context)
}

// AuthenticationSetup serves setup for a new installation.
type AuthenticationSetup interface {
	SetupHandler(c *gin.Context)
	SetupStatusHandler(c *gin.Context)
}

// Credentials manages the credential views that workspace routes expose.
type Credentials interface {
	Clear(id string) error
	Create(in credentialapi.CredentialInput) (credentialapi.CredentialView, error)
	Get(id string) (credentialapi.CredentialView, error)
	List() ([]credentialapi.CredentialView, error)
	Remove(id string) error
	Revoke(id string) error
	Update(id string, in credentialapi.CredentialInput) (credentialapi.CredentialView, error)
}

// CodexDeviceFlow starts, polls, and cancels a Codex device login.
type CodexDeviceFlow interface {
	Cancel(owner string, sessionID string)
	Poll(ctx context.Context, owner string, sessionID string) (device.CodexDevicePoll, error)
	Start(ctx context.Context, owner string, name string, credentialID string) (device.CodexDeviceStart, error)
}

// GitHubDeviceFlow starts, polls, and cancels a GitHub device login.
type GitHubDeviceFlow interface {
	Cancel(owner string, sessionID string)
	Enabled() bool
	Poll(ctx context.Context, owner string, sessionID string) (device.GitHubDevicePoll, error)
	Start(ctx context.Context, owner string, name string, credentialID string) (device.GitHubDeviceStart, error)
}
