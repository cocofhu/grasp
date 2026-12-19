package api

import (
	"errors"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
)

var (
	// ErrTeamValidation is returned for invalid bootstrap payloads.
	ErrTeamValidation = errors.New("team bootstrap validation failed")
	// ErrTeamAgentConflict is returned when a target agent name already exists.
	ErrTeamAgentConflict = errors.New("agent name already exists")
	// ErrTeamSessionNotFound is returned when a bootstrap session id is unknown.
	ErrTeamSessionNotFound = errors.New("team bootstrap session not found")
)

// TeamBootstrapRequest is the body for POST /api/agent-teams/bootstrap.
type TeamBootstrapRequest struct {
	Prefix                string               `json:"prefix"`
	ModelConfigurationID  string               `json:"modelConfigurationId"`
	ModelConfigurationIDs []string             `json:"modelConfigurationIds,omitempty"`
	Region                string               `json:"region,omitempty"`
	MCP                   []agentapi.MCPServer `json:"mcp,omitempty"`
	Env                   map[string]string    `json:"env,omitempty"`
}

// TeamBootstrapEvent is one progress log line for the UI.
type TeamBootstrapEvent struct {
	Kind    string `json:"kind"` // sys|ok|warn|mcp|err
	Message string `json:"message"`
	At      string `json:"at"`
}

// TeamBootstrapResource is one created resource for the progress panel.
type TeamBootstrapResource struct {
	Kind   TeamResourceKind `json:"kind"` // installation|agent
	Name   string           `json:"name"`
	Detail string           `json:"detail,omitempty"`
}

// TeamBootstrapSession tracks an in-flight or finished team bootstrap.
type TeamBootstrapSession struct {
	ID         string                  `json:"id"`
	Status     TeamSessionStatus       `json:"status"` // starting|running|ready|failed
	Error      string                  `json:"error,omitempty"`
	Prefix     string                  `json:"prefix,omitempty"`
	AgentNames []string                `json:"agentNames,omitempty"`
	Events     []TeamBootstrapEvent    `json:"events"`
	Resources  []TeamBootstrapResource `json:"resources"`
	CreatedAt  time.Time               `json:"createdAt"`
	UpdatedAt  time.Time               `json:"updatedAt"`
}

// TeamSessionStatus tracks the lifecycle of a team bootstrap session.
//
//grasp:enum
type TeamSessionStatus string

const (
	TeamSessionStarting TeamSessionStatus = "starting"
	TeamSessionRunning  TeamSessionStatus = "running"
	TeamSessionReady    TeamSessionStatus = "ready"
	TeamSessionFailed   TeamSessionStatus = "failed"
)

// TeamResourceKind identifies an installation or agent reported by team setup.
//
//grasp:enum
type TeamResourceKind string

const (
	TeamResourceKindAgent        TeamResourceKind = "agent"
	TeamResourceKindInstallation TeamResourceKind = "installation"
)

// Team provisions and observes one team session at a time.
type Team interface {
	Bootstrap(TeamBootstrapRequest) (TeamBootstrapSession, error)
	GetSession(string) (TeamBootstrapSession, error)
	Retry(string) (TeamBootstrapSession, error)
	ListTemplates() []agentapi.TeamRoleTemplate
}
