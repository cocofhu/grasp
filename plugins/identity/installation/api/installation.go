// Package api defines Installation data and service contracts.
package api

import (
	"errors"
	"net/http"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

var (
	// ErrInstallationMissing means that the database has no initialized installation.
	ErrInstallationMissing            = errors.New("installation not initialized")
	ErrEmptyInstallationName          = apperr.New(http.StatusBadRequest, identitycodes.InstallationNameRequired, "enter an installation name", nil)
	ErrUnknownModelDisplayNameTooLong = apperr.New(http.StatusBadRequest, identitycodes.ModelDisplayNameTooLong, "the display name can have at most 64 characters", nil)

	// Deprecated: installation profile updates no longer accept shared variables.
	ErrSecretPlaceholderOnNewKey = apperr.New(http.StatusBadRequest, identitycodes.SecretPlaceholderNewKey, "a new or renamed key cannot keep the masked value", nil)
	// Deprecated: installation profile updates no longer accept shared variables.
	ErrSecretPlaceholderOnPublicValue = apperr.New(http.StatusBadRequest, identitycodes.SecretPlaceholderPublicValue, "a value that is no longer secret cannot keep the mask", nil)
)

// Profile is the installation configuration used by other modules.
type Profile struct {
	ID                      string
	Name                    string
	Description             string
	UnknownModelDisplayName string
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// InstallationPatch uses nil to leave a field unchanged.
type InstallationPatch struct {
	Name                    *string `json:"name"`
	Description             *string `json:"description"`
	UnknownModelDisplayName *string `json:"unknownModelDisplayName"`
}

type Details struct {
	CreatedAt               time.Time `json:"createdAt"`
	Description             string    `json:"description"`
	Name                    string    `json:"name"`
	TotalTokens             *int64    `json:"totalTokens"`
	UnknownModelDisplayName string    `json:"unknownModelDisplayName"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

// TokenBreakdown distinguishes unreported usage (nil) from a reported zero.
type TokenBreakdown struct {
	Total *int64
}

type ProfileReader interface {
	Installation() (Profile, error)
}

type Service interface {
	ProfileReader
	Update(InstallationPatch) (Profile, error)
	TokenBreakdown() TokenBreakdown
}
