package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

type logRecords interface {
	SandboxLogName(id uint) (string, error)
	ReadSandboxArchivedLog(name string) (string, error)
}

type liveLogs interface {
	ProbeStatus(ctx context.Context, name string) (string, error)
	Logs(ctx context.Context, name string, tail int) (string, error)
}

// ReadSandboxLog reads the running workload's output when available.
func ReadSandboxLog(ctx context.Context, id uint, records logRecords, workloads liveLogs) (content string, live bool, err error) {
	name, err := records.SandboxLogName(id)
	if err != nil {
		return "", false, err
	}
	status, probeErr := workloads.ProbeStatus(ctx, name)
	if probeErr == nil && status == string(sandboxstate.SandboxObservationRunning) {
		content, err = workloads.Logs(ctx, name, 5000)
		return content, err == nil, err
	}
	content, err = records.ReadSandboxArchivedLog(name)
	// A saved log is still usable while the gateway is unavailable. Without it,
	// only a definitive missing guest means there is no log source.
	if err != nil && probeErr != nil && !gateway.GatewayRecordMissing(probeErr) {
		return "", false, probeErr
	}
	return content, false, err
}
