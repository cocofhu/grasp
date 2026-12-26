package api

import (
	"context"
	"time"
)

// SSHKey identifies an account’s registered public SSH key.
type SSHKey struct {
	ID          uint       `json:"id"`
	Name        string     `json:"name"`
	PublicKey   string     `json:"publicKey"`
	Fingerprint string     `json:"fingerprint"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
}

type SSHKeys interface {
	List(ctx context.Context, username string) ([]SSHKey, error)
	HasKey(ctx context.Context, username string) bool
	Add(ctx context.Context, username, name, line string) (SSHKey, error)
	Delete(ctx context.Context, username string, id uint) error
}

type SSHIdentity struct {
	Username    string
	Fingerprint string
}

// SSHPolicy is the gateway policy applied to one authorization check.
type SSHPolicy struct {
	AdminsOnly bool
}

type SSHKeyAuthorizer interface {
	AuthorizeSSHKey(ctx context.Context, fingerprint, canonicalPublicKey string, policy *SSHPolicy) (SSHIdentity, error)
}

// SSHGatewayKeys shares revocation notifications with the same authorizer.
type SSHGatewayKeys interface {
	SSHKeyAuthorizer
	SetRevokeHook(func(fingerprint string))
}
