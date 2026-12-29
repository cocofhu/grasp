package api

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

type ProjectService struct {
	ID           string `json:"id"`
	SpaceID      string `json:"spaceId"`
	RepositoryID string `json:"repositoryId"`
	Directory    string `json:"directory"`
	Name         string `json:"name"`
	Command      string `json:"command"`
	Port         int    `json:"port"`
	HealthPath   string `json:"healthPath"`
	Revision     uint64 `json:"revision"`
	RunID        string `json:"runId"`
	RunVersion   uint64 `json:"runVersion"`
}

type ServiceInput struct {
	Action  ServiceAction  `json:"action"`
	Service ProjectService `json:"service"`
	Cursor  int64          `json:"cursor"`
}
type ServiceReply struct {
	Service   ProjectService `json:"service"`
	Available bool           `json:"available"`
	Unknown   bool           `json:"unknown"`
	Running   bool           `json:"running"`
	Ready     bool           `json:"ready"`
	Failed    bool           `json:"failed"`
	Log       string         `json:"log"`
	Next      int64          `json:"next"`
	Gap       bool           `json:"gap"`
}
