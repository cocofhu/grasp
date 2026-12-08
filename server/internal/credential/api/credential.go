// Package api defines the workspaces' credential and device login contracts.
package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/envauth"
)

// CredentialInput is the write shape used by the credential API.
// Value is optional on update: an omitted/blank value keeps the current secret
// unless Clear is true. The service never returns Value.
type CredentialInput struct {
	Purpose    envauth.CredentialPurpose    `json:"purpose"`
	Issuer     string                       `json:"issuer"`
	ToolID     string                       `json:"toolId"`
	SecretKind envauth.CredentialSecretKind `json:"secretKind"`
	Host       string                       `json:"host"`
	Type       envauth.CredentialType       `json:"type"`
	Provider   string                       `json:"provider"`
	Name       string                       `json:"name"`
	Target     string                       `json:"target"`
	TargetType string                       `json:"targetType"`
	TargetID   string                       `json:"targetId"`
	EnvKey     string                       `json:"envKey"`
	Value      string                       `json:"value"`
	Metadata   map[string]any               `json:"metadata"`
	Enabled    *bool                        `json:"enabled"`
	Clear      bool                         `json:"clear"`
	// KnownHosts is accepted only for purpose=ssh. Nil keeps the stored text;
	// an empty string clears it.
	KnownHosts *string `json:"knownHosts"`
}

// CredentialView is safe for API/UI use. Masked is derived from the
// encrypted value and never contains any plaintext.
type CredentialView struct {
	Purpose        envauth.CredentialPurpose `json:"purpose,omitempty"`
	Issuer         string                    `json:"issuer,omitempty"`
	ToolID         string                    `json:"toolId,omitempty"`
	SecretKind     string                    `json:"secretKind,omitempty"`
	Host           string                    `json:"host,omitempty"`
	SecretRevision uint64                    `json:"secretRevision"`
	ID             string                    `json:"id"`
	Type           string                    `json:"type"`
	Provider       string                    `json:"provider,omitempty"`
	Name           string                    `json:"name"`
	Target         string                    `json:"target,omitempty"`
	TargetType     string                    `json:"targetType,omitempty"`
	TargetID       string                    `json:"targetId,omitempty"`
	EnvKey         string                    `json:"envKey,omitempty"`
	KnownHosts     string                    `json:"knownHosts,omitempty"`
	Masked         string                    `json:"masked,omitempty"`
	Source         string                    `json:"source,omitempty"`
	Configured     bool                      `json:"configured"`
	Enabled        bool                      `json:"enabled"`
	RevokedAt      *time.Time                `json:"revokedAt,omitempty"`
	Metadata       map[string]any            `json:"metadata,omitempty"`
	CreatedAt      time.Time                 `json:"createdAt"`
	UpdatedAt      time.Time                 `json:"updatedAt"`
	CodexLogin     *CodexLoginInfo           `json:"codexLogin,omitempty"`
}

var (
	ErrCredentialNotFound   = errors.New("credential not found")
	ErrCredentialType       = errors.New("credential type is required")
	ErrCredentialName       = errors.New("credential name is required")
	ErrCredentialTarget     = errors.New("custom credential target is required")
	ErrCredentialEnvKey     = errors.New("credential env key must be a valid identifier and not a platform-reserved key")
	ErrCredentialAliasTaken = errors.New("credential alias already exists for this kind")
	ErrCredentialPurpose    = errors.New("invalid credential purpose, tool or secret kind")
	ErrCredentialKnownHosts = errors.New("SSH known hosts must not contain NUL characters")
)

// CredentialAliasTakenError is returned when a new alias matches another
// credential of the same kind. Alias is the existing display name.
type CredentialAliasTakenError struct{ Alias string }

func (e *CredentialAliasTakenError) Error() string { return ErrCredentialAliasTaken.Error() }
func (e *CredentialAliasTakenError) Unwrap() error { return ErrCredentialAliasTaken }

var ErrKimiCodeAPIKeyOnly = apperr.New(http.StatusBadRequest, apperr.KimiCodeAPIKeyOnly, "only a Kimi Code subscription API key is accepted here", nil)

// ModelCredential is the credential details used for model routing.
// Routing validates its connection and choices before calling DecryptSecret.
type ModelCredential struct {
	ID                string
	Current           bool
	Purpose           envauth.CredentialPurpose
	MatchesTool       bool
	SecretKind        envauth.CredentialSecretKind
	Enabled           bool
	RevokedAt         *time.Time
	SecretRevision    uint64
	HasSecret         bool
	HasNonBlankSecret bool
	DecryptSecret     func() (string, error)
}
