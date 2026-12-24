package store

import (
	"context"
	"errors"
	"time"
)

// CheckoutBinding makes a validated repository visible to other catalog
// publishers for the lifetime of this exact checkout reservation.
type CheckoutBinding struct {
	RepositoryID string
	Publish      func(context.Context) error
}

// WithGitCatalog serializes a read and replacement of the guest's entire Git
// catalog. No transaction, connection or row lock spans the remote operation.
// A crashed publisher loses the reservation after the installer deadline.
func (s *Store) WithGitCatalog(ctx context.Context, project Project, publish func(context.Context, Project, []TaskSpace) error) (err error) {
	until, err := s.reserveCatalog(ctx, project)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		released := s.dbFor(cleanup).Model(&Project{}).Where("id = ? AND git_catalog_until = ?", project.ID, until).UpdateColumn("git_catalog_until", 0)
		err = errors.Join(err, requireChanged(released, 1))
	}()
	// The guest may wait for a four-minute clone before the installer
	// can acquire the workspace lock. The installer has 30 seconds.
	work, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// A workspace can arrive while we wait. Read its selection first
	// so the project catalog includes every repository in this snapshot.
	spaces, err := s.Spaces(work, []string{project.ID})
	if err != nil {
		return err
	}
	current, err := s.Project(work, project.Owner, project.ID)
	if err != nil {
		return err
	}
	if current.GitCatalogUntil != until {
		return changed()
	}
	return publish(work, current, spaces)
}

func (s *Store) reserveCatalog(ctx context.Context, project Project) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	for {
		now, err := s.Now(ctx)
		if err != nil {
			return 0, errors.Join(ctx.Err(), err)
		}
		until := now.Add(6 * time.Minute).UnixMilli()
		result := s.dbFor(ctx).Model(&Project{}).Where("id = ? AND owner = ? AND git_catalog_until <= ?", project.ID, project.Owner, now.UnixMilli()).UpdateColumn("git_catalog_until", until)
		if result.Error != nil {
			// GORM can wrap only the rollback error if database/sql has already
			// closed the transaction. Keep the cancellation cause observable.
			return 0, errors.Join(ctx.Err(), result.Error)
		}
		if result.RowsAffected == 1 {
			return until, nil
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
