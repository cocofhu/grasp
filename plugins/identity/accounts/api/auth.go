package api

import (
	"context"
	"time"
)

// Session is the validated identity carried between the HTTP entry points.
type Session struct {
	ID             string    `json:"-"`
	Username       string    `json:"username"`
	AccountVersion uint64    `json:"-"`
	ExpiresAt      time.Time `json:"expires_at"`
	CreatedAt      time.Time `json:"created_at"`
	TenantID       string    `json:"-"`
}

type IssuedSession struct {
	*Session
	Token string `json:"-"`
}

type Account struct {
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"is_admin"`
	Disabled  bool      `json:"disabled"`
	Version   uint64    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type AccountPatch struct {
	IsAdmin  *bool `json:"is_admin"`
	Disabled *bool `json:"disabled"`
}

type Installation interface {
	InstallationID(ctx context.Context) (string, error)
	SetupRequired(ctx context.Context) (bool, error)
	IssueSetupCode(ctx context.Context) (string, error)
	Setup(ctx context.Context, code, username, password string) (*IssuedSession, error)
}

type Sessions interface {
	Login(ctx context.Context, username, password string) (*IssuedSession, error)
	ValidateSession(ctx context.Context, token string) (*Session, error)
	ActiveSession(ctx context.Context, id string) (*Session, error)
	DeleteSession(ctx context.Context, token string) error
	IsAdmin(ctx context.Context, username string) bool
}

type Accounts interface {
	ListAccounts(ctx context.Context) ([]Account, error)
	CreateAccount(ctx context.Context, actor *Session, username, password string, admin bool) (Account, error)
	UpdateAccount(ctx context.Context, actor *Session, username string, patch AccountPatch) (Account, error)
	ChangePassword(ctx context.Context, actor *Session, current, next string) error
	ResetPassword(ctx context.Context, actor *Session, username, password string) error
}

// Auth groups the separate Identity contracts needed at composition.
type Auth struct {
	Installation Installation
	Sessions     Sessions
	Accounts     Accounts
}

// AuditChange receives only the authenticated actor and the affected account.
// Its context carries the same transaction as the account write.
type AuditChange func(ctx context.Context, actor, action, target string) error
