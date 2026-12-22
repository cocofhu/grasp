// Package app captures Git comparisons for shared project workspaces.
package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/worktree"
	"github.com/cocofhu/grasp/internal/worktree/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

type Service struct {
	db           database.Handle
	owners       Owners
	slots        chan struct{}
	locks        [64]sync.Mutex
	maxPackBytes int64
}

// New shares a small capture budget across interactive and automatic work.
func New(db *gorm.DB, maxPackBytes int64, owners Owners) *Service {
	if maxPackBytes <= 0 {
		maxPackBytes = 128 << 20
	}
	return &Service{db: database.NewHandle(db), owners: owners, slots: make(chan struct{}, 4), maxPackBytes: maxPackBytes}
}

func directory(repo api.Repo) string {
	if repo.RepoDirName != "" {
		return repo.RepoDirName
	}
	return reporef.RepoNameFromURL(repo.RepoURL)
}

func (s *Service) acquire(ctx context.Context) (func(), error) {
	select {
	case s.slots <- struct{}{}:
		return func() { <-s.slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) scoped(db *gorm.DB, scope api.Scope) *gorm.DB {
	return db.Where("space_id = ? AND generation = ?", scope.SpaceID, scope.Generation)
}

func (s *Service) ownerMutex(scope api.Scope) *sync.Mutex {
	return &s.locks[sha256.Sum256([]byte(scope.SpaceID))[0]%uint8(len(s.locks))]
}

// Initialize reserves the baseline before reading Git. A failed first read
// stays unavailable, since a later successful read can already include edits.
func (s *Service) Initialize(ctx context.Context, sb worktree.Snapshots, scope api.Scope) {
	if s == nil || sb == nil || len(scope.Repos) == 0 {
		return
	}
	mu := s.ownerMutex(scope)
	mu.Lock()
	defer mu.Unlock()
	if scope.SpaceID == "" {
		return
	}
	scope, err := s.currentScope(s.db.For(ctx).WithContext(ctx), scope)
	if err != nil {
		s.report(scope, err)
		return
	}
	row := store.WorkspaceChangeBaseline{SpaceID: scope.SpaceID, Generation: scope.Generation}
	claimed := false
	err = s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.owners.LockSpace(tx, scope.SpaceID); err != nil {
			return err
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		claimed = res.RowsAffected > 0
		return res.Error
	})
	if err != nil {
		s.report(scope, err)
		return
	}
	captureCtx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	if !claimed {
		if err := s.scoped(s.db.For(ctx).WithContext(captureCtx), scope).Take(&row).Error; err != nil {
			s.report(scope, err)
			return
		}
		s.report(scope, s.extendBaseline(captureCtx, sb, scope, &row))
		return
	}
	queries := make([]worktree.Query, len(scope.Repos))
	for i, repo := range scope.Repos {
		queries[i] = baselineQuery(scope, directory(repo), "")
	}
	trees, err := s.capture(captureCtx, sb, queries)
	if err == nil {
		row.Trees = trees
		err = s.saveBaseline(captureCtx, scope, &row)
	}
	if err != nil || len(trees) == 0 {
		s.report(scope, err)
		return
	}
	_, err = s.compare(captureCtx, sb, scope, trees, trees, time.Now().UTC())
	s.report(scope, err)
	s.report(scope, s.archiveBaseline(ctx, sb, scope, &row))
}

func (s *Service) capture(ctx context.Context, sb worktree.Snapshots, queries []worktree.Query) (api.Trees, error) {
	release, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	trees, err := sb.CaptureWorkspaceTrees(ctx, queries)
	if err != nil {
		return nil, err
	}
	out := make(api.Trees, len(trees))
	for i, tree := range trees {
		if !tree.Unavailable && tree.Ref != "" {
			out[queries[i].Directory] = api.Tree{Ref: tree.Ref, Head: tree.Head, Branch: tree.Branch}
		}
	}
	return out, nil
}

// Finish records the shared checkout after a chat settles or before the project sleeps.
func (s *Service) Finish(ctx context.Context, sb worktree.Snapshots, scope api.Scope) {
	if s == nil || sb == nil || len(scope.Repos) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 24*time.Second)
	defer cancel()
	_, err := s.record(ctx, sb, scope)
	s.report(scope, err)
}

func (s *Service) Refresh(ctx context.Context, sb worktree.Snapshots, scope api.Scope) error {
	if s == nil || sb == nil || len(scope.Repos) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 24*time.Second)
	defer cancel()
	_, err := s.record(ctx, sb, scope)
	return archiveError(err)
}

func (s *Service) record(ctx context.Context, sb worktree.Snapshots, scope api.Scope) (*store.WorkspaceChangeSnapshot, error) {
	lock := s.ownerMutex(scope)
	lock.Lock()
	defer lock.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var baseline store.WorkspaceChangeBaseline
	baselineErr := s.scoped(s.db.For(ctx).WithContext(ctx), scope).Take(&baseline).Error
	if baselineErr != nil && !errors.Is(baselineErr, gorm.ErrRecordNotFound) {
		return nil, baselineErr
	}
	if len(baseline.Trees) == 0 {
		return nil, nil
	}
	scope, err := s.currentScope(s.db.For(ctx).WithContext(ctx), scope)
	if err != nil {
		return nil, err
	}
	if err := s.extendBaseline(ctx, sb, scope, &baseline); err != nil {
		return nil, err
	}
	queries := make([]worktree.Query, 0, len(baseline.Trees))
	for _, repo := range scope.Repos {
		dir := directory(repo)
		if _, ok := baseline.Trees[dir]; ok {
			queries = append(queries, worktree.Query{Directory: dir})
		}
	}
	if len(queries) != len(baseline.Trees) {
		return nil, api.ErrUnavailable
	}
	after, err := s.capture(ctx, sb, queries)
	if err != nil {
		return nil, err
	}
	at := time.Now().UTC()
	return s.compare(ctx, sb, scope, baseline.Trees, after, at)
}

func (s *Service) compare(ctx context.Context, sb worktree.Snapshots, scope api.Scope, before, after api.Trees, at time.Time) (*store.WorkspaceChangeSnapshot, error) {
	release, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	item := &store.WorkspaceChangeSnapshot{
		ID: uuid.NewString(), SpaceID: scope.SpaceID, Generation: scope.Generation,
		Workspace: scope.Workspace, CapturedAt: at,
		Repos: make([]store.WorkspaceChangeRepository, len(scope.Repos)),
	}
	queries := make([]worktree.Query, 0, len(scope.Repos))
	indexes := make([]int, 0, len(scope.Repos))
	for i, repo := range scope.Repos {
		dir := directory(repo)
		from, to := before[dir], after[dir]
		name := repo.Name
		if name == "" {
			name = dir
		}
		item.Repos[i] = store.WorkspaceChangeRepository{
			Name: name, Directory: dir, Branch: to.Branch, BaseBranch: from.Branch, BaseSHA: from.Head,
			HeadSHA: to.Head, From: from.Ref, To: to.Ref, Files: []store.WorkspaceChangePath{},
		}
		if from.Ref == "" || to.Ref == "" {
			item.Repos[i].Unavailable = true
			continue
		}
		queries = append(queries, worktree.Query{Directory: dir, From: from.Ref, To: to.Ref})
		indexes = append(indexes, i)
	}
	if len(queries) == 0 {
		return nil, api.ErrUnavailable
	}
	last, readErr := selectLatest(s.comparisons(s.db.For(ctx).WithContext(ctx), scope, scope.Workspace))
	if readErr == nil && sameComparison(last, item) {
		return last, nil
	}
	raw, err := sb.CompareWorkspaceTrees(ctx, queries)
	if err != nil {
		return nil, err
	}
	s.recoverBaseline(ctx, sb, scope, before, queries, raw)
	content, available := collectWorkspaceComparison(item, indexes, raw)
	if !available {
		return nil, api.ErrUnavailable
	}
	archiveCtx, err := s.stageArchive(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	err = s.db.For(archiveCtx).WithContext(archiveCtx).Transaction(func(tx *gorm.DB) error {
		if err := s.owners.LockSpace(tx, scope.SpaceID); err != nil {
			return err
		}
		latest, err := s.currentScope(tx, scope)
		if err != nil {
			return err
		}
		if !slices.Equal(scope.Repos, latest.Repos) {
			return api.ErrUnavailable
		}
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		if len(content) > 0 {
			if err := tx.CreateInBatches(&content, 25).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(&store.WorkspaceChangeGarbage{ID: item.ID}).Error; err != nil {
			return err
		}
		return s.prune(tx, scope)
	})
	if err != nil {
		s.abandonArchive(ctx, item.ID)
		return nil, err
	}
	return item, nil
}

func collectWorkspaceComparison(item *store.WorkspaceChangeSnapshot, indexes []int, reports []worktree.Diff) ([]store.WorkspaceChangeContent, bool) {
	content := make([]store.WorkspaceChangeContent, 0)
	available := false
	for i, report := range reports {
		repo := &item.Repos[indexes[i]]
		repo.Unavailable = report.Unavailable
		if report.Unavailable {
			continue
		}
		available = true
		repo.Added, repo.Deleted, repo.FileCount = report.Added, report.Deleted, report.FileCount
		for _, file := range report.Files {
			path, payload := changeFile(item.ID, file)
			repo.Files = append(repo.Files, path)
			if path.HasPatch || path.HasBefore || path.HasAfter {
				content = append(content, payload)
			}
		}
	}
	return content, available
}

func changeFile(snapshot string, file worktree.FileDiff) (store.WorkspaceChangePath, store.WorkspaceChangeContent) {
	id := uuid.NewString()
	path := store.WorkspaceChangePath{
		ID: id, Path: file.Path, PreviousPath: file.PreviousPath, Status: file.Status,
		Added: file.Added, Deleted: file.Deleted,
		HasPatch: file.Patch != nil, HasBefore: file.Before != nil, HasAfter: file.After != nil,
	}
	part := store.WorkspaceChangeContent{SnapshotID: snapshot, FileID: id}
	if path.HasPatch {
		part.Patch = *file.Patch
	}
	if path.HasBefore {
		part.Before = *file.Before
	}
	if path.HasAfter {
		part.After = *file.After
	}
	return path, part
}

func sameComparison(last, next *store.WorkspaceChangeSnapshot) bool {
	if last == nil || len(last.Repos) != len(next.Repos) {
		return false
	}
	for i, a := range last.Repos {
		b := next.Repos[i]
		// The refs in a persisted row are populated by the JSON serializer.
		if a.Unavailable || a.From == "" || a.To == "" || a.From != b.From || a.To != b.To || a.Branch != b.Branch || a.HeadSHA != b.HeadSHA {
			return false
		}
	}
	return true
}

func (s *Service) report(scope api.Scope, err error) {
	if err != nil {
		log.Debug().Str("spaceId", scope.SpaceID).Msg("workspace change snapshot unavailable")
	}
}
