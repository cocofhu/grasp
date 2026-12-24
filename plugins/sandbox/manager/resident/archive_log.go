package resident

import (
	"context"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/plugins/identity/audit/api/redact"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// archiveLog keeps diagnostic output by gateway allocation ID across chats.
// A missing or empty log leaves the previous snapshot intact. A read failure
// must never block teardown.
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
		out = redact.TruncateTailBytes(out, maxBytes, "…(truncated)…\n")
	}
	if err := sandboxrecords.NewRecords(s.db).SaveArchive(name, out); err != nil {
		log.Warn().Err(err).Str("name", name).Msg("archive sandbox log failed")
	}
}
