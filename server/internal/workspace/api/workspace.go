// Package api defines Workspace data and service contracts.
package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
)

var (
	// ErrWorkspaceMissing means that the database has no initialized workspace.
	ErrWorkspaceMissing               = errors.New("workspace not initialized")
	ErrEmptyWorkspaceName             = apperr.New(http.StatusBadRequest, apperr.WorkspaceNameRequired, "enter a workspace name", nil)
	ErrUnknownModelDisplayNameTooLong = apperr.New(http.StatusBadRequest, apperr.ModelDisplayNameTooLong, "the display name can have at most 64 characters", nil)
	ErrSecretPlaceholderOnNewKey      = apperr.New(http.StatusBadRequest, apperr.SecretPlaceholderNewKey, "a new or renamed key cannot keep the masked value", nil)
	ErrSecretPlaceholderOnPublicValue = apperr.New(http.StatusBadRequest, apperr.SecretPlaceholderPublicValue, "a value that is no longer secret cannot keep the mask", nil)
)

// Profile is the workspace configuration used by other modules.
type Profile struct {
	ID                      string
	Name                    string
	Description             string
	UnknownModelDisplayName string
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

// WorkspacePatch uses nil to leave a field unchanged.
type WorkspacePatch struct {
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
	WorkflowCount           int64     `json:"workflowCount"`
	WorkflowTokens          *int64    `json:"workflowTokens"`
}

// TokenBreakdown distinguishes unreported usage (nil) from a reported zero.
type TokenBreakdown struct {
	Total    *int64
	Workflow *int64
}

type ProfileReader interface {
	Workspace() (Profile, error)
}

type Service interface {
	ProfileReader
	Update(WorkspacePatch) (Profile, error)
	TokenBreakdown() TokenBreakdown
}
