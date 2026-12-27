package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type Records struct{ db database.Handle }

func NewRecords(db *gorm.DB) *Records { return &Records{db: database.NewHandle(db)} }

// connection preserves the supplied GORM session for operations without a request context.
func (s *Records) connection() *gorm.DB { return s.db.For(context.Background()) }

// Get loads the persisted sandbox without consulting the gateway.
func (s *Records) Get(id uint) (*sandboxrecord.Resident, error) {
	return readResident(s.connection(), id)
}

// GetContext joins the caller's transaction when reading a stored sandbox ID.
func (s *Records) GetContext(ctx context.Context, id uint) (*sandboxrecord.Resident, error) {
	return readResident(s.db.For(ctx).WithContext(ctx), id)
}

func readResident(db *gorm.DB, id uint) (*sandboxrecord.Resident, error) {
	var row sandboxschema.Sandbox
	if err := db.First(&row, id).Error; err != nil {
		return nil, err
	}
	if err := liveWorkspace(db, &row); err != nil {
		return nil, err
	}
	resident := sandboxrecord.Resident(row)
	return &resident, nil
}

// Bind the predicate before decoding any resident, including its serialized
// workspace and recovery data. Never treat an empty owner as an unscoped read.
func (s *Records) owned(ctx context.Context, owner string) *gorm.DB {
	return s.db.For(ctx).WithContext(ctx).Where(projectBinding).Where("project_owner = ?", owner)
}

func (s *Records) GetOwned(ctx context.Context, id uint, owner string) (*sandboxrecord.Resident, error) {
	if owner == "" {
		return nil, gorm.ErrRecordNotFound
	}
	row, err := readResident(s.owned(ctx, owner), id)
	if err != nil {
		return nil, err
	}
	if !row.OwnedBy(owner) {
		return nil, gorm.ErrRecordNotFound
	}
	return row, nil
}

func (s *Records) ListOwned(ctx context.Context, owner string) ([]sandboxrecord.Resident, error) {
	if owner == "" {
		return []sandboxrecord.Resident{}, nil
	}
	rows, err := readResidents(s.owned(ctx, owner).Order("created_at desc"))
	if err != nil {
		return nil, err
	}
	// A case-insensitive database collation can match a different principal.
	return slices.DeleteFunc(rows, func(row sandboxrecord.Resident) bool { return !row.OwnedBy(owner) }), nil
}

// DataPlanePassword resolves only the credential needed for a gateway dial.
// An empty name or failed lookup must never select another sandbox.
func (s *Records) DataPlanePassword(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var row sandboxschema.Sandbox
	if err := s.connection().Select("token").Where("name = ?", name).First(&row).Error; err != nil {
		return ""
	}
	return row.Token
}

func (s *Records) ByName(name string) (*sandboxrecord.Resident, error) {
	var row sandboxschema.Sandbox
	if err := s.connection().Where("name = ?", name).First(&row).Error; err != nil {
		return nil, err
	}
	if err := liveWorkspace(s.connection(), &row); err != nil {
		return nil, err
	}
	resident := sandboxrecord.Resident(row)
	return &resident, nil
}

func readResidents(q *gorm.DB) ([]sandboxrecord.Resident, error) {
	var rows []sandboxschema.Sandbox
	err := q.Find(&rows).Error
	if err != nil || rows == nil {
		return nil, err
	}
	var snapshot leaseSnapshot
	residents := make([]sandboxrecord.Resident, len(rows))
	for i := range rows {
		if err := snapshot.filter(q, &rows[i]); err != nil {
			return nil, err
		}
		residents[i] = sandboxrecord.Resident(rows[i])
	}
	return residents, err
}

func (s *Records) IDByName(name string) uint {
	var row sandboxschema.Sandbox
	if s.connection().Select("id").Where("name = ?", name).First(&row).Error != nil {
		return 0
	}
	return row.ID
}

// ActivityTime puts activity, IDE disconnects and automatic idle decisions
// on the same primary clock, even when different controllers record them.
func (s *Records) ActivityTime(ctx context.Context) (time.Time, error) {
	return leaseTime(s.db.For(ctx).WithContext(ctx))
}

func (s *Records) Touch(id uint, at time.Time) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status NOT IN ?", id,
		[]string{string(sandboxstate.SandboxStatusSaving), string(sandboxstate.SandboxStatusStopped), string(sandboxstate.SandboxStatusDeleting)}).
		Update("last_active_at", at).Error
}

func (s *Records) MarkModelActivity(id uint, at time.Time) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ? AND status <> ?", id, sandboxstate.SandboxStatusDeleting).
		Where("model_active_at IS NULL OR model_active_at < ?", at).
		Updates(map[string]any{"model_active_at": at, "last_active_at": at}).Error
}

// SetKeepAlive commits the project policy and idle clock together. Turning
// reclaim back on gives the environment a full interval before its next sweep.
func (s *Records) SetKeepAlive(ctx context.Context, id uint, on bool, now time.Time) error {
	values := map[string]any{"keep_alive": on}
	if !on {
		values["model_active_at"] = now
	}
	// A verified release is irreversible even when the gateway has not
	// finished stopping the guest. Do not acknowledge a late policy change.
	q := s.db.For(ctx).WithContext(ctx).Model(&sandboxschema.Sandbox{}).
		Where(projectBinding).Where("id = ? AND status <> ?", id, sandboxstate.SandboxStatusDeleting)
	result := beforeRelease(q).Updates(values)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return sandboxapi.ErrWorkspaceBusy
	}
	return nil
}

func (s *Records) BeginRemoval(id uint) error {
	return beginRemoval(s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id)).Error
}

// BeginOwnedRemoval commits irreversible cleanup intent only if the writer
// that archived this guest still holds the project.
func (s *Records) BeginOwnedRemoval(id uint, owner, name string) error {
	return s.withSaveOwner(id, owner, func(q *gorm.DB) error {
		return savedTransition(beginRemoval(q.Where("name = ?", name)))
	})
}

func beginRemoval(q *gorm.DB) *gorm.DB {
	return q.Updates(map[string]any{
		"cleanup_pending": true, "status": sandboxstate.SandboxStatusDeleting,
	})
}

func (s *Records) MarkReleased(id uint) error {
	return s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Update("status", sandboxstate.SandboxStatusStopped).Error
}

func (s *Records) Delete(id uint) error {
	return s.connection().Delete(&sandboxschema.Sandbox{}, id).Error
}
