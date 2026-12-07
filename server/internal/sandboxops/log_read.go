package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
)

type logRecords interface {
	SandboxLogName(id uint) (string, error)
	ReadSandboxArchivedLog(name string) (string, error)
}

type liveLogs interface {
	Status(ctx context.Context, name string) string
	Logs(ctx context.Context, name string, tail int) (string, error)
}

// ReadSandboxLog reads the running workload's output when available.
func ReadSandboxLog(ctx context.Context, id uint, records logRecords, workloads liveLogs) (content string, live bool, err error) {
	name, err := records.SandboxLogName(id)
	if err != nil {
		return "", false, err
	}
	if workloads.Status(ctx, name) == string(models.SandboxObservationRunning) {
		out, err := workloads.Logs(ctx, name, 5000)
		if err != nil {
			return "", false, err
		}
		return out, true, nil
	}
	content, err = records.ReadSandboxArchivedLog(name)
	return content, false, err
}
