package store

import (
	"context"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type Store struct {
	db database.Handle
}

func New(db *gorm.DB) *Store {
	return &Store{db: database.NewHandle(db)}
}

func (s *Store) List() ([]Repository, error) {
	var rows []Repository
	err := s.db.For(context.Background()).Find(&rows).Error
	return rows, err
}

func (s *Store) Get(id string) (Repository, bool, error) {
	var row Repository
	err := s.db.For(context.Background()).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	return row, err == nil, err
}

func (s *Store) NameTaken(name, exceptID string) bool {
	var n int64
	s.db.For(context.Background()).Model(&Repository{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n)
	return n > 0
}

func (s *Store) Exists(id string) (bool, error) {
	var n int64
	err := s.db.For(context.Background()).Model(&Repository{}).Where("id = ?", id).Count(&n).Error
	return n != 0, err
}

func (s *Store) Create(row *Repository) error {
	return s.db.For(context.Background()).Create(row).Error
}

func (s *Store) Save(row *Repository) error {
	return s.db.For(context.Background()).Save(row).Error
}

// LockRepositories takes catalog locks in a stable order before either publishing
// new references or checking that a deletion cannot invalidate a workspace.
func (s *Store) LockRepositories(ctx context.Context, ids []string) error {
	var rows []Repository
	err := s.db.For(ctx).Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", ids).Order("id").Find(&rows).Error
	if err != nil {
		return err
	}
	// References use exact IDs even when the database collation folds case.
	found := make(map[string]bool, len(rows))
	for _, row := range rows {
		found[row.ID] = true
	}
	for _, id := range ids {
		if !found[id] {
			return apperr.New(http.StatusNotFound, projectscodes.RepositoryNotFound, "repository not found", nil)
		}
	}
	return nil
}

func (s *Store) DeleteRepository(ctx context.Context, id string) error {
	return s.db.For(ctx).Delete(&Repository{}, "id = ?", id).Error
}

func (s *Store) Touch(id string) {
	now := time.Now()
	s.db.For(context.Background()).Model(&Repository{}).Where("id = ?", id).UpdateColumn("last_used_at", &now)
}
