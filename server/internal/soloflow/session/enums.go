package session

import "github.com/cocofhu/grasp/internal/conversationwire"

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

const (
	// SoloListFilter selects which Solo session statuses to list.
	SoloListFilterUnset  = ""
	SoloListFilterActive = "active"
)
