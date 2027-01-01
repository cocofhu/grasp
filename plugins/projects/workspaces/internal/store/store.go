package store

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

type Store struct{ db database.Handle }

func New(db *gorm.DB) *Store { return &Store{db: database.NewHandle(db)} }

func (s *Store) dbFor(ctx context.Context) *gorm.DB {
	return s.db.For(ctx).WithContext(ctx)
}

// Now uses the same clock for every controller, including after lock waits.
func (s *Store) Now(ctx context.Context) (time.Time, error) {
	return databaseTime(s.dbFor(ctx))
}

func databaseTime(tx *gorm.DB) (time.Time, error) {
	var millis int64
	if err := tx.Raw("SELECT " + sqlutil.ClockMillis(tx)).Scan(&millis).Error; err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(millis).UTC(), nil
}

func (s *Store) Space(ctx context.Context, projectID, spaceID string) (TaskSpace, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Where("project_id = ? AND id = ?", projectID, spaceID).Take(&row).Error
	return row, err
}

// CheckoutOrigin retains the original member descriptors for read-only
// verification of a completed checkout after its source has been removed.
func (s *Store) CheckoutOrigin(ctx context.Context, projectID, spaceID string) (TaskSpace, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Unscoped().Where("project_id = ? AND id = ?", projectID, spaceID).Take(&row).Error
	return row, err
}

func (s *Store) Spaces(ctx context.Context, projects []string) ([]TaskSpace, error) {
	var rows []TaskSpace
	err := s.dbFor(ctx).Where("project_id IN ?", projects).Order("created_at, id").Find(&rows).Error
	return rows, err
}

// RetainedTrees supplies checkout receipts even after project membership
// has been released. A retained directory may already have been reclaimed.
func (s *Store) RetainedTrees(ctx context.Context, projectID string) ([]worktree.Tree, error) {
	var rows []retainedSpace
	err := s.dbFor(ctx).Model(&TaskSpace{}).Unscoped().Select("id", "repos").
		Where("project_id = ? AND deleted_at IS NOT NULL", projectID).
		Order("deleted_at DESC, id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	var trees []worktree.Tree
	for _, row := range rows {
		for _, member := range row.Repos {
			if member.Ready {
				trees = append(trees, worktree.Tree{Retained: true, SpaceID: row.ID, RepoDir: member.RepoDirName,
					URL: member.Origin, Branch: member.Branch, BaseSHA: member.BaseSHA})
			}
		}
	}
	return trees, nil
}

func (s *Store) ByRequest(ctx context.Context, projectID, requestID string) (TaskSpace, bool, error) {
	var row TaskSpace
	err := s.dbFor(ctx).Unscoped().Where("project_id = ? AND request_id = ?", projectID, requestID).Take(&row).Error
	if err == nil && (row.DeletedAt.Valid || row.RemovalID != "") {
		return TaskSpace{}, false, changed()
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TaskSpace{}, false, nil
	}
	return row, err == nil, err
}

func changed() error {
	return apperr.New(http.StatusConflict, apperr.RequestConflict, "workspace changed. Refresh and retry", nil)
}

// Create inserts both records atomically. The unique key also protects first
// use by multiple server processes.
func (s *Store) Create(ctx context.Context, project Project, root TaskSpace) (Project, error) {
	var result Project
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&project).Error; err != nil {
			return err
		}
		// Take the SQLite writer before inspecting deleted request keys.
		var removed int64
		if err := tx.Model(&ProjectLifecycle{}).Where("owner = ? AND request_id = ? AND deleted = ?", project.Owner, project.RequestID, true).Count(&removed).Error; err != nil {
			return err
		}
		if removed > 0 {
			return changed()
		}
		if err := projectRequest(tx, project.Owner, project.RequestID).Take(&result).Error; err != nil {
			return err
		}
		if result.Digest != project.Digest {
			return changed()
		}
		if result.ID == project.ID {
			return tx.Create(&root).Error
		}
		return nil
	})
	return result, err
}

// AddSpace serializes clone catalog changes via optimistic concurrency,
// independently of agents editing files in an existing checkout.
func (s *Store) AddSpace(ctx context.Context, project *Project, t *TaskSpace, reserveSession func(context.Context) error) error {
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		change := projectRevision(tx, project).
			Select("Repos", "Revision").Updates(&Project{Repos: project.Repos, Revision: project.Revision + 1})
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected != 1 {
			return changed()
		}
		// A conflicting session request rolls back the catalog change too.
		if reserveSession != nil {
			if err := reserveSession(database.WithTx(ctx, tx)); err != nil {
				return err
			}
		}
		return tx.Create(t).Error
	})
}

func (s *Store) SaveProgress(ctx context.Context, t *TaskSpace) error {
	return saveProgress(available(s.dbFor(ctx)), t)
}

func saveProgress(db *gorm.DB, t *TaskSpace) error {
	next := t.Revision + 1
	change := db.Model(&TaskSpace{}).Where("id = ? AND project_id = ? AND revision = ? AND removal_id = ?", t.ID, t.ProjectID, t.Revision, "").
		Select("Repos", "QueuedScripts", "Revision", "Ready", "CheckoutUntil", "CheckoutRepoID").
		Updates(&TaskSpace{Repos: t.Repos, QueuedScripts: t.QueuedScripts, Revision: next, Ready: t.Ready})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected != 1 {
		return changed()
	}
	t.Revision, t.CheckoutUntil, t.CheckoutRepoID = next, 0, ""
	return nil
}

func available(db *gorm.DB) *gorm.DB {
	// Checkout deadlines are persisted in seconds. Evaluate the predicate
	// in the conditional write, including during setup and removal.
	return db.Where("checkout_until <= (" + sqlutil.ClockMillis(db) + ") / 1000")
}

// Allow for prepare, receipt recovery and population (five minutes each).
// The reservation outlives the I/O deadline, even if cleanup cannot reach DB.
const checkoutTimeout = 15 * time.Minute

// Checkout reserves one revision with a short conditional update. Neither
// the connection nor a row lock is held during sandbox I/O. A replacement
// after expiry always has a newer revision, so a late receipt cannot win.
func (s *Store) Checkout(ctx context.Context, t *TaskSpace, repoID string, apply func(context.Context, CheckoutBinding)) error {
	work, cancel := context.WithTimeout(ctx, checkoutTimeout)
	defer cancel()
	now, err := s.Now(work)
	if err != nil {
		return err
	}
	until := now.Add(checkoutTimeout + time.Minute).Unix()
	claim := t.Revision + 1
	reserve := available(s.dbFor(work)).Model(&TaskSpace{}).
		Where("project_id = ? AND id = ? AND revision = ? AND removal_id = ?", t.ProjectID, t.ID, t.Revision, "").
		Updates(map[string]any{"revision": claim, "checkout_until": until, "checkout_repo_id": ""})
	if err := requireChanged(reserve, 1); err != nil {
		return err
	}
	binding := CheckoutBinding{RepositoryID: repoID}
	binding.Publish = func(ctx context.Context) error {
		return requireChanged(s.dbFor(ctx).Model(&TaskSpace{}).
			Where("project_id = ? AND id = ? AND revision = ? AND checkout_until = ?", t.ProjectID, t.ID, claim, until).
			UpdateColumn("checkout_repo_id", repoID), 1)
	}
	apply(work, binding)
	next := *t
	next.Revision = claim
	err = s.dbFor(work).Transaction(func(tx *gorm.DB) error {
		if err := pinSetup(tx, &next, repoID); err != nil {
			return err
		}
		current, err := lockTaskSpace(tx, next.ProjectID, next.ID)
		if err != nil {
			return err
		}
		if current.Revision != claim || current.CheckoutUntil != until || len(current.Repos) != len(next.Repos) {
			return changed()
		}
		// The reservation pins the selection, but a peer can finish setup
		// for an already prepared repository during the sandbox call.
		// Only the current batch can refresh its queued jobs. Preserve
		// their timestamps unless another worker has already claimed one.
		for i, repo := range current.Repos {
			if repo.Ready && repo.Setup != nil && repo.Setup.State != api.SetupQueued {
				next.Repos[i].Setup = repo.Setup
				delete(next.QueuedScripts, repo.RepositoryID)
			}
		}
		return saveProgress(tx.Where("checkout_until = ?", until), &next)
	})
	if err == nil {
		*t = next
		return nil
	}
	// Leave the unconfirmed selection intact for receipt recovery, including
	// when the request was cancelled after the sandbox created the checkout.
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	release := s.dbFor(cleanup).Model(&TaskSpace{}).
		Where("project_id = ? AND id = ? AND revision = ? AND checkout_until = ?", t.ProjectID, t.ID, claim, until).
		Updates(map[string]any{"revision": claim + 1, "checkout_until": 0, "checkout_repo_id": ""})
	return errors.Join(err, release.Error)
}

// RenameSpace leaves checkout state and the creation digest untouched.
func (s *Store) RenameSpace(ctx context.Context, row *TaskSpace, name string) error {
	change := available(s.dbFor(ctx)).Model(&TaskSpace{}).
		Where("id = ? AND project_id = ? AND revision = ? AND removal_id = ?", row.ID, row.ProjectID, row.Revision, "").
		Select("Name", "Revision").Updates(&TaskSpace{Name: name, Revision: row.Revision + 1})
	if err := requireChanged(change, 1); err != nil {
		return err
	}
	row.Name = name
	row.Revision++
	return nil
}

// RenameProject preserves the creation digest and all workspace identities.
func (s *Store) RenameProject(ctx context.Context, project *Project, name string) error {
	change := projectRevision(s.dbFor(ctx), project).
		Select("Name", "Revision").Updates(&Project{Name: name, Revision: project.Revision + 1})
	if err := requireChanged(change, 1); err != nil {
		return err
	}
	project.Name = name
	project.Revision++
	return nil
}

// SaveIcon updates only the owner's icon, leaving repository settings untouched.
func (s *Store) SaveIcon(ctx context.Context, project *Project) error {
	change := projectRevision(s.dbFor(ctx), project).
		Select("Icon", "Revision").Updates(&Project{Icon: project.Icon, Revision: project.Revision + 1})
	if err := requireChanged(change, 1); err != nil {
		return err
	}
	project.Revision++
	return nil
}

// AppendRepository binds the clone descriptor and root choice atomically.
// Existing task worktrees keep their own independent repository selections.
func (s *Store) AppendRepository(ctx context.Context, p *Project, root *TaskSpace) error {
	err := s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		result := projectRevision(tx, p).Select("Repos", "Revision").Updates(&Project{Repos: p.Repos, Revision: p.Revision + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return changed()
		}
		return saveProgress(available(tx), root)
	})
	if err == nil {
		p.Revision++
	}
	return err
}
