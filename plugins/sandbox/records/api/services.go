package api

import "errors"

var ErrServiceNotShared = errors.New("service is not shared")

//grasp:enum
type ServiceAction string

const (
	ServiceSave   ServiceAction = "save"
	ServiceStart  ServiceAction = "start"
	ServiceStop   ServiceAction = "stop"
	ServiceLogs   ServiceAction = "logs"
	ServiceStatus ServiceAction = "status"
	ServiceRemove ServiceAction = "remove"
)

const SandboxModeEnvironment = "sandbox.env"

type ProjectService struct {
	ID             string `json:"id"`
	SpaceID        string `json:"spaceId"`
	RepositoryID   string `json:"repositoryId"`
	Directory      string `json:"directory"`
	Name           string `json:"name"`
	Command        string `json:"command"`
	Shared         bool   `json:"shared"`
	EnvironmentRef string `json:"environmentRef,omitempty"`
	Port           int    `json:"port"`
	HealthPath     string `json:"healthPath"`
	Revision       uint64 `json:"revision"`
	RunID          string `json:"runId"`
	RunVersion     uint64 `json:"runVersion"`
}

type ServiceInput struct {
	// Actor is bound by the authenticated transport and never decoded from JSON.
	Actor    string         `json:"-"`
	Action   ServiceAction  `json:"action"`
	Service  ProjectService `json:"service"`
	Cursor   int64          `json:"cursor"`
	LogRunID string         `json:"logRunId,omitempty"`
}

type ServiceRun struct {
	RunID   string `json:"runId"`
	Version uint64 `json:"version"`
}

type ServiceReply struct {
	ModesUnavailable bool           `json:"modesUnavailable,omitempty"`
	RecentRuns       []ServiceRun   `json:"recentRuns,omitempty"`
	Service          ProjectService `json:"service"`
	Available        bool           `json:"available"`
	Unknown          bool           `json:"unknown"`
	Running          bool           `json:"running"`
	Ready            bool           `json:"ready"`
	Failed           bool           `json:"failed"`
	Log              string         `json:"log"`
	Next             int64          `json:"next"`
	Gap              bool           `json:"gap"`
}
