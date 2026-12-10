package api

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
)

var (
	// ErrEmptyWorkflowName is returned when a workflow name is blank or whitespace-only.
	ErrEmptyWorkflowName = apperr.New(http.StatusBadRequest, apperr.WorkflowNameRequired, "enter a name", nil)
	// ErrWorkflowNameExists is returned when another workflow already uses the name.
	ErrWorkflowNameExists = apperr.New(http.StatusConflict, apperr.WorkflowNameExists, "a workflow with this name already exists", nil)
	// ErrWorkflowNotFound is returned when the requested workflow does not exist.
	ErrWorkflowNotFound = errors.New("workflow not found")
	// ErrInvalidWorkflowLanguage is returned for unsupported workflow languages.
	ErrInvalidWorkflowLanguage = errors.New("invalid workflow language")
)

// ErrWorkflowVersionNotFound is returned when a requested version row is missing.
var ErrWorkflowVersionNotFound = errors.New("version not found")
