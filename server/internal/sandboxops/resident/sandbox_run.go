package resident

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/rs/zerolog/log"
)

// ErrSandboxAbsent means this run node has no sandbox row, or the container is
// not running and the row is not still creating or pulling. Handlers answer
// HTTP 200 with found:false so the browser does not log a failed fetch.
var ErrSandboxAbsent = sandboxapi.ErrSandboxAbsent

type runResidents interface {
	SetKeepAlive(string, bool) error
	KeepAlive(models.SandboxPurpose, uint, string) bool
	Cancel(context.Context, string) error
}

// SetRunKeepAlive turns automatic idle reclaim off or back on for a run's
// sandboxes. Turning it back on restarts their full idle interval.
func (s *Service) SetRunKeepAlive(runID string, on bool) error {
	return s.runResidents.SetKeepAlive(runID, on)
}

func (s *Service) CancelRunSandboxes(ctx context.Context, runID string) error {
	return s.runResidents.Cancel(ctx, runID)
}

// archiveLog captures a container's combined stdout/stderr and upserts it into
// the sandbox_logs table (keyed by container name), copying run/node/profile
// attribution from the live sandbox row when present. Best-effort: a container
// that is already gone (empty output) is skipped so we never clobber a prior
// good snapshot with an empty one. Read failures are logged and skipped — they
// must not block teardown.
func (s *Service) archiveLog(ctx context.Context, name string) {
	if name == "" {
		return
	}
	out, err := s.mgr.Logs(ctx, name, 5000)
	if err != nil {
		log.Warn().Err(err).Str("name", name).Msg("archive sandbox log: read failed")
		return
	}
	if strings.TrimSpace(out) == "" {
		return
	}
	// Cap stored size to keep the DB lean while preserving the tail (where
	// failures usually surface).
	const maxBytes = 256 * 1024
	if len(out) > maxBytes {
		out = textutil.TruncateTailBytes(out, maxBytes, "…(truncated)…\n")
	}
	if err := sandboxrecords.NewRecords(s.db).SaveArchive(name, out); err != nil {
		log.Warn().Err(err).Str("name", name).Msg("archive sandbox log failed")
	}
}
