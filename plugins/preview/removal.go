package preview

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
)

// RemovePreview targets the registration the user saw, even if the session
// has since registered another application on the same port.
func (s *Service) RemovePreview(ctx context.Context, session string, id uint, stop bool) (previewapi.Removal, error) {
	if session == "" || id == 0 {
		return previewapi.RemovalUnknown, previewapi.ErrRegistrationGone
	}
	defer s.lockPreviewKey("session:" + session)()
	rec, err := s.findPreview(s.db.WithContext(ctx).Where("session_id = ? AND id = ?", session, id))
	if err != nil {
		return previewapi.RemovalUnknown, err
	}
	if rec == nil {
		return previewapi.RemovalUnknown, previewapi.ErrRegistrationGone
	}
	if rec.SandboxName != "" {
		defer s.lockPreviewKey("sandbox:" + rec.SandboxName)()
	}
	stop = stop && s.canStopListener(ctx, *rec)
	var run func(context.Context) (string, error)
	var prepareErr error
	if stop && s.mgr != nil {
		run, prepareErr = s.mgr.PrepareScript(ctx, rec.SandboxName, 5*time.Second, "bash", stopListenerScript(*rec))
	}
	result := previewapi.PreviewRemoved
	var old previewschema.PreviewShot
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if stop {
			// Lock all references in a stable order. Concurrent removals must
			// leave a single last user responsible for stopping the process.
			var refs []uint
			err := tx.Model(&previewschema.SessionPreviewPort{}).Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("sandbox_name = ? AND (port = ? OR keepalive_p_id = ?)", rec.SandboxName, rec.Port, rec.KeepalivePID).
				Order("id").Pluck("id", &refs).Error
			if err != nil {
				return err
			}
			if len(refs) > 1 {
				result = previewapi.PreviewShared
			}
		}
		if err := revokeRegistration(tx, session, id, &old); err != nil {
			return err
		}
		// Hold the registration until the listener check completes. A failed
		// execution rolls back the route and image changes for a safe retry.
		if stop && result != previewapi.PreviewShared {
			if prepareErr != nil || run == nil {
				return errors.Join(previewapi.ErrStopFailed, prepareErr)
			}
			var err error
			result, err = stopListener(ctx, run)
			return err
		}
		return nil
	})
	if err != nil {
		return previewapi.RemovalUnknown, err
	}
	s.sweepFiles(old.Files)
	return result, nil
}

func revokeRegistration(tx *gorm.DB, session string, id uint, old *previewschema.PreviewShot) error {
	deleted := tx.Where("session_id = ? AND id = ?", session, id).Delete(&previewschema.SessionPreviewPort{})
	if deleted.Error != nil {
		return deleted.Error
	}
	if deleted.RowsAffected != 1 {
		return previewapi.ErrRegistrationGone
	}
	if err := tx.Where("registration_id = ?", id).Delete(&previewschema.PreviewAccessGrant{}).Error; err != nil {
		return err
	}
	return clearShot(tx, id, old)
}

func (s *Service) canStopListener(ctx context.Context, rec previewtypes.PreviewPort) bool {
	if rec.Kind != previewtypes.PreviewPortKindPort || rec.URL != "" || rec.SandboxName == "" ||
		rec.Port <= 0 || rec.Port > 65535 || previewPortReserved(rec.Port) || rec.KeepalivePID <= 1 || rec.RegisteredAt.IsZero() {
		return false
	}
	sb, ok := s.binding(ctx, rec.SessionID, "")
	return ok && sb.Running && sb.Name == rec.SandboxName
}

func stopListener(ctx context.Context, run func(context.Context) (string, error)) (previewapi.Removal, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := run(ctx)
	if err != nil {
		return previewapi.RemovalUnknown, errors.Join(previewapi.ErrStopFailed, err)
	}
	switch strings.TrimSpace(out) {
	case "STOPPED":
		return previewapi.PreviewStopped, nil
	case "GONE":
		return previewapi.PreviewRemoved, nil
	default:
		return previewapi.RemovalUnknown, previewapi.ErrStopFailed
	}
}

// Use only persisted numbers. Match the registered listener, exclude PID
// reuse after registration, and signal through a pidfd so even an exit
// between verification and signalling cannot target another process.
func stopListenerScript(rec previewtypes.PreviewPort) string {
	return listenerScript(rec.Port, fmt.Sprintf(`
set -o pipefail
current="$(listeners)"
python3 -I - %d %d "$current" <<'PY'
import os, select, signal, sys, time
from pathlib import Path

pid, registered = map(int, sys.argv[1:3])
def gone():
    print("GONE")
    sys.exit(0)

rows = [line.split() for line in sys.argv[3].splitlines()]
if any(len(row) != 2 for row in rows):
    sys.exit(1)
if pid <= 1 or not any(row[1] == str(pid) for row in rows):
    gone()
try:
    fd = os.pidfd_open(pid)
    ticks = int(Path(f"/proc/{pid}/stat").read_bytes().rsplit(b")", 1)[1].split()[19])
    boot = time.time_ns() - time.clock_gettime_ns(time.CLOCK_BOOTTIME)
    if boot + ticks * 1_000_000_000 // os.sysconf("SC_CLK_TCK") > registered:
        gone()
    poll = select.poll()
    poll.register(fd, select.POLLIN)
    signal.pidfd_send_signal(fd, signal.SIGTERM)
    if not poll.poll(2500):
        sys.exit(1)
    print("STOPPED")
except (FileNotFoundError, ProcessLookupError):
    gone()
PY
`, rec.KeepalivePID, rec.RegisteredAt.UnixNano()))
}
