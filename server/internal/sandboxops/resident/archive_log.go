package resident

import (
	"context"
	"strings"

	"github.com/rs/zerolog/log"

	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox/api/storage"
	"github.com/cocofhu/grasp/internal/textutil"
)

// archiveLog captures a container's combined stdout/stderr and upserts it into
// the sandbox_logs table (keyed by container name), retaining diagnostic
// output independently of any chat. Best-effort: a container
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
