package ports

import (
	"context"

	"github.com/gin-gonic/gin"

	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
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
	SessionFromRequest(c *gin.Context) (*identityapi.Session, error)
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

// Credentials manages the credential views that installation routes expose.
type Credentials interface {
	Clear(id string) error
	Create(in credentialapi.CredentialInput) (credentialapi.CredentialView, error)
	Get(id string) (credentialapi.CredentialView, error)
	List() ([]credentialapi.CredentialView, error)
	Remove(id string) error
	Revoke(id string) error
	Update(id string, in credentialapi.CredentialInput) (credentialapi.CredentialView, error)
}
