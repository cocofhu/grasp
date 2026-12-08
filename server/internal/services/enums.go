package services

import (
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/envauth"
)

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

// SoloPhase tracks a live Solo turn's progress.
//
//grasp:enum
type SoloPhase string

const (
	SoloPhasePreparing SoloPhase = "preparing"
	SoloPhaseRunning   SoloPhase = "running"
	SoloPhaseIdle      SoloPhase = ""
)

// SoloEvent identifies Solo-specific stream messages.
//
//grasp:enum
type SoloEvent string

const (
	SoloEventStatus    SoloEvent = "status"
	SoloEventPhase     SoloEvent = "phase"
	SoloEventModel     SoloEvent = "model"
	SoloEventExecution SoloEvent = "execution"
	SoloEventArtifact  SoloEvent = "artifact"
)

// EnvSource identifies which layer supplied a Solo environment key. Project-sourced keys remain in older sessions.
type EnvSource = envauth.EnvSource

const (
	EnvSourcePlatform   = envauth.EnvSourcePlatform
	EnvSourceAgent      = envauth.EnvSourceAgent
	EnvSourceProject    = envauth.EnvSourceProject
	EnvSourceCredential = envauth.EnvSourceCredential
	EnvSourceSystem     = envauth.EnvSourceSystem
)

const (
	githubErrNotFound     = conversationwire.GitHubNotFound
	githubErrUnauthorized = conversationwire.GitHubUnauthorized
	githubErrForbidden    = conversationwire.GitHubForbidden
	githubErrRateLimited  = conversationwire.GitHubRateLimited
	githubErrUpstream     = conversationwire.GitHubUpstream
	githubErrInvalid      = conversationwire.GitHubInvalid
)

const referenceHintNoRepo = conversationwire.NoRepository

const referenceSearchSourceSearch = conversationwire.ReferenceSearchSourceSearch

// TeamResourceKind identifies a workspace or agent reported by team setup.
//
//grasp:enum
type TeamResourceKind string

const (
	TeamResourceKindAgent     TeamResourceKind = "agent"
	TeamResourceKindWorkspace TeamResourceKind = "workspace"
)

const (
	// SoloListFilter selects which Solo session statuses to list.
	SoloListFilterUnset  = ""
	SoloListFilterActive = "active"
)
