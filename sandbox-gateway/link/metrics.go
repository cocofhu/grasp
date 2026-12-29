package link

// TmpfsWorkspaceEnv is set by the container launcher, never by a project.
// Its value is the only path eligible for private tmpfs accounting. An empty
// value opts out, including on a PVC or a host-mounted workspace.
const TmpfsWorkspaceEnv = "GRASP_RUNNER_TMPFS_WORKSPACE"

// MetricSample carries one instance-local measurement. Missing keys indicate
// unobservable values and must not be interpreted as zero.
type MetricSample struct {
	Version  int                `json:"version"`
	Boot     string             `json:"boot"`
	Sequence int64              `json:"sequence"`
	At       int64              `json:"at"`
	Millis   int64              `json:"millis"`
	Values   map[string]float64 `json:"values"`
}
