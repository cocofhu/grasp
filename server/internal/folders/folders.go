// Package folders manages account-owned folders and their workspaces. Only
// folder and Git operations live here. Sessions own conversations and turns.
package folders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/folders/internal/store"
	"github.com/cocofhu/grasp/internal/repository"
)

const (
	personalRequest = "personal"
	memberDir       = ".grasp-spaces"
	defaultRequest  = "root"
)

type Service struct {
	sessions  api.WorkspaceSessions
	mutations sync.Map // Folder Git metadata operations only, never Agent writes.
	store     *store.Store
	projects  api.Catalog
	acquire   api.Acquire
	resolve   envauth.GitCredentialFunc
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB, projects api.Catalog, acquire api.Acquire, resolve envauth.GitCredentialFunc) *Service {
	return &Service{store: store.New(db), projects: projects, acquire: acquire, resolve: resolve}
}

func NewProjectReferences(db *gorm.DB) api.ProjectReferences {
	return store.New(db)
}

// publish holds catalog locks only while recording durable references.
// The subsequent clone and worktree operations run after the transaction.
func (s *Service) publish(ctx context.Context, members []api.Repo, save func(context.Context) error) error {
	if len(members) == 0 {
		return save(ctx)
	}
	ids := make([]string, len(members))
	for i, member := range members {
		ids[i] = member.ProjectID
	}
	return s.projects.PublishReferences(ctx, ids, save)
}

func digest(v any) string {
	// The request DTOs contain only strings and slices.
	payload, _ := json.Marshal(v)
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:])
}

func invalid(message string) error {
	return apperr.New(http.StatusBadRequest, apperr.RequestInvalid, message, nil)
}

func conflict(message string) error {
	return apperr.New(http.StatusConflict, apperr.RequestConflict, message, nil)
}

func lookupError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperr.New(http.StatusNotFound, apperr.ResourceNotFound, "folder or workspace not found", nil)
	}
	return err
}

func unauthorized() error {
	return apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "authentication required", nil)
}

func validRequest(id, name string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id && name != "" &&
		utf8.RuneCountInString(name) <= 160 && !strings.ContainsAny(name, "\r\n\x00")
}

func (s *Service) snapshot(choices []repository.RepoChoice) ([]repository.SessionRepo, error) {
	if len(choices) == 0 {
		return []repository.SessionRepo{}, nil
	}
	if s.projects == nil {
		return nil, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "catalog unavailable", nil)
	}
	repos, err := s.projects.Snapshot(choices)
	if err != nil {
		return nil, err
	}
	if len(repos) != len(choices) {
		return nil, invalid("invalid repository selection")
	}
	return repos, checkBases(repos)
}

var dirName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func checkBases(repos []repository.SessionRepo) error {
	projects := make(map[string]bool)
	dirs := map[string]bool{memberDir: true, ".git": true, ".": true, "..": true}
	for _, repo := range repos {
		dir := repo.RepoDirName
		if repo.ProjectID == "" || projects[repo.ProjectID] || !dirName.MatchString(dir) || dirs[dir] ||
			strings.ContainsAny(repo.RepoURL+repo.Branch, "\x00\r\n|,") || strings.HasPrefix(repo.Branch, "-") {
			return invalid("duplicate repository or invalid clone location")
		}
		projects[repo.ProjectID] = true
		dirs[dir] = true
	}
	return nil
}

func (s *Service) newFolder(ctx context.Context, user string, in api.FolderInput, personal bool) (store.Folder, error) {
	if strings.TrimSpace(user) == "" {
		return store.Folder{}, unauthorized()
	}
	in.Name = strings.TrimSpace(in.Name)
	if !personal && !validRequest(in.RequestID, in.Name) {
		return store.Folder{}, invalid("expected request UUID and folder name")
	}
	signature := digest(in)
	if found, ok, err := s.store.Existing(ctx, user, in.RequestID); err != nil || ok {
		if ok && signature != found.Digest {
			return store.Folder{}, conflict("request ID reused for a different folder")
		}
		return found, err
	}
	repos, err := s.snapshot(in.Repos)
	if err != nil {
		return store.Folder{}, err
	}
	f := store.Folder{ID: uuid.NewString(), Owner: user, RequestID: in.RequestID, Digest: signature, Name: in.Name,
		Personal: personal, DefaultSpaceID: uuid.NewString(), Repos: repos}
	root := store.TaskSpace{ID: f.DefaultSpaceID, FolderID: f.ID, RequestID: defaultRequest, Digest: signature,
		Name: f.Name, Ready: true, Repos: make([]api.Repo, 0, len(repos))}
	for _, r := range repos {
		root.Repos = append(root.Repos, api.Repo{ProjectID: r.ProjectID, Name: r.Name, RepoDirName: r.RepoDirName, Branch: r.Branch, Ready: true})
	}
	var created store.Folder
	err = s.publish(ctx, root.Repos, func(tx context.Context) error {
		var err error
		created, err = s.store.Create(tx, f, root)
		return err
	})
	return created, err
}

func (s *Service) folder(ctx context.Context, user, folderID string) (store.Folder, error) {
	if strings.TrimSpace(user) == "" {
		return store.Folder{}, unauthorized()
	}
	if folderID == "" {
		return s.newFolder(ctx, user, api.FolderInput{RequestID: personalRequest, Name: "Personal space"}, true)
	}
	f, err := s.store.Folder(ctx, user, folderID)
	return f, lookupError(err)
}

func (s *Service) space(ctx context.Context, f store.Folder, id string) (store.TaskSpace, error) {
	if id == "" {
		id = f.DefaultSpaceID
	}
	sp, err := s.store.Space(ctx, f.ID, id)
	if err == nil && sp.RemovalID != "" {
		return store.TaskSpace{}, conflict("workspace removal in progress")
	}
	return sp, lookupError(err)
}

func spaceView(t store.TaskSpace) api.Space {
	exposeSetupProgress(&t)
	return api.Space{ID: t.ID, Name: t.Name, FolderID: t.FolderID, ParentID: t.ParentID, Ready: t.Ready && t.RemovalID == "", Repos: t.Repos,
		Hidden: t.Hidden, RemovalPending: t.RemovalID != ""}
}

func (s *Service) views(ctx context.Context, rows []store.Folder) ([]api.Folder, error) {
	list := make([]api.Folder, len(rows))
	ids := make([]string, len(rows))
	indexes := map[string]int{}
	for i, f := range rows {
		ids[i] = f.ID
		indexes[f.ID] = i
		list[i] = api.Folder{ID: f.ID, SetupScripts: f.SetupScripts, Name: f.Name, Personal: f.Personal, DefaultSpaceID: f.DefaultSpaceID, Spaces: []api.Space{}}
	}
	spaces, err := s.store.Spaces(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, sp := range spaces {
		f := &list[indexes[sp.FolderID]]
		f.Spaces = append(f.Spaces, spaceView(sp))
	}
	return list, nil
}

func (s *Service) List(ctx context.Context, user string) ([]api.Folder, error) {
	if _, err := s.folder(ctx, user, ""); err != nil {
		return nil, err
	}
	rows, err := s.store.Folders(ctx, user)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, rows)
}

func (s *Service) CreateFolder(ctx context.Context, user string, in api.FolderInput) (api.Folder, error) {
	f, err := s.newFolder(ctx, user, in, false)
	if err != nil {
		return api.Folder{}, err
	}
	list, err := s.views(ctx, []store.Folder{f})
	if err != nil {
		return api.Folder{}, err
	}
	return list[0], nil
}

func baseOf(f store.Folder, id string) (repository.SessionRepo, bool) {
	for _, repo := range f.Repos {
		if repo.ProjectID == id {
			return repo, true
		}
	}
	return repository.SessionRepo{}, false
}

func spaceRepos(f store.Folder, sp store.TaskSpace) ([]repository.SessionRepo, error) {
	repos := make([]repository.SessionRepo, 0, len(sp.Repos))
	for _, member := range sp.Repos {
		if sp.Ready && !member.Ready {
			continue
		}
		r, ok := baseOf(f, member.ProjectID)
		if !ok {
			return nil, conflict("workspace references an unknown repository")
		}
		r.Branch, r.Position = member.Branch, len(repos)
		repos = append(repos, r)
	}
	return repos, nil
}

// Resolve never starts a sandbox. The caller must refuse to start a session
// until the complete workspace reports Ready.
func (s *Service) Resolve(ctx context.Context, user, folderID, spaceID string) (api.Location, error) {
	f, err := s.folder(ctx, user, folderID)
	if err != nil {
		return api.Location{}, err
	}
	sp, err := s.space(ctx, f, spaceID)
	if err != nil {
		return api.Location{}, err
	}
	dir := "."
	if sp.ID != f.DefaultSpaceID {
		dir = path.Join(memberDir, sp.ID)
	}
	repos, err := spaceRepos(f, sp)
	if err != nil {
		return api.Location{}, err
	}
	// Bootstrap only the folder's initial selection. Child repositories
	// may still be pending or unavailable. They are managed by prepare.
	rootRepos := repos
	if sp.ID != f.DefaultSpaceID {
		rootRepos, err = s.initialRepos(ctx, f)
		if err != nil {
			return api.Location{}, err
		}
	}
	return api.Location{FolderID: f.ID, SpaceID: sp.ID, Dir: dir, Ready: sp.Ready, Repos: rootRepos, SpaceRepos: repos}, nil
}

func (s *Service) initialRepos(ctx context.Context, f store.Folder) ([]repository.SessionRepo, error) {
	root, err := s.space(ctx, f, f.DefaultSpaceID)
	if err != nil {
		return nil, err
	}
	return spaceRepos(f, root)
}
