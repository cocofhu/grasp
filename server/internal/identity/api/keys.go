package api

import (
	"context"
	"time"
)

// Key describes a workflow API key. It never carries the stored hash.
type Key struct {
	ID        string
	Name      string
	KeyPrefix string
	CreatedAt time.Time
	RevokedAt *time.Time
}

// CreatedKey includes the plaintext returned only from creation.
type CreatedKey struct {
	Key       Key
	Plaintext string
}

type WorkflowBearerValidator interface {
	ValidateBearer(ctx context.Context, plaintext string) (workflowID string, ok bool)
}

type WorkflowAPIKeys interface {
	WorkflowBearerValidator
	Create(ctx context.Context, workflowID, name string, creator ...string) (CreatedKey, error)
	List(ctx context.Context, workflowID string) []Key
	Revoke(ctx context.Context, workflowID, keyID string) bool
}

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

type SSHKeyAuthorizer interface {
	AuthorizeSSHKey(ctx context.Context, fingerprint, canonicalPublicKey string) (SSHIdentity, error)
}
