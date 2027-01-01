// Package projects manages account-owned projects and their workspaces. Only
// project and Git operations live here. Sessions own conversations and turns.
package projects

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/projectstate"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

const (
	memberDir = ".grasp-spaces"
)

type Service struct {
	legacyProjectWriters bool

	lifecycleProbe func(context.Context, string, string, projectstate.LifecycleAction) (projectstate.ResourceImpact, error)
	lifecycleApply func(context.Context, string, string, projectstate.LifecycleAction) error
	clearPreviews  func(context.Context, string, []string, bool) error
	checkServices  func(context.Context, string, []string) error
	activeAccount  func(context.Context, string) error
	auditMember    func(context.Context, string, string, string, string) error
	auditAccess    func(context.Context, api.AccessEvent) error
	sessions       api.WorkspaceSessions
	mutations      sync.Map // Project Git metadata operations only, never Agent writes.
	store          *store.Store
	repositories   api.Catalog
	acquire        api.Acquire
	resolve        envauth.GitCredentialFunc

	setupMu      sync.Mutex
	setupCtx     context.Context
	cancelSetups context.CancelFunc
	setupWG      sync.WaitGroup
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB, repositories api.Catalog, acquire api.Acquire, resolve envauth.GitCredentialFunc) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		legacyProjectWriters: os.Getenv("GRASP_ROLLOUT_SOURCE_TABLES") == "46",

		store: store.New(db), repositories: repositories, acquire: acquire, resolve: resolve,
		setupCtx: ctx, cancelSetups: cancel,
	}
}

func NewRepositoryReferences(db *gorm.DB) api.RepositoryReferences {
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
		ids[i] = member.RepositoryID
	}
	return s.repositories.PublishReferences(ctx, ids, save)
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
		return apperr.New(http.StatusNotFound, apperr.ResourceNotFound, "project or workspace not found", nil)
	}
	return err
}

func unauthorized() error {
	return apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "authentication required", nil)
}

func validRequest(id, name string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id && validName(name)
}

func validName(name string) bool {
	return name != "" &&
		utf8.RuneCountInString(name) <= 160 && !strings.ContainsAny(name, "\r\n\x00")
}

func (s *Service) snapshot(choices []reporef.RepoChoice) ([]reporef.SessionRepo, error) {
	if len(choices) == 0 {
		return []reporef.SessionRepo{}, nil
	}
	if s.repositories == nil {
		return nil, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "catalog unavailable", nil)
	}
	repos, err := s.repositories.Snapshot(choices)
	if err != nil {
		return nil, err
	}
	if len(repos) != len(choices) {
		return nil, invalid("invalid repository selection")
	}
	return repos, checkBases(repos)
}

var dirName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func checkBases(repos []reporef.SessionRepo) error {
	repositories := make(map[string]bool)
	dirs := map[string]bool{memberDir: true, ".git": true, ".": true, "..": true}
	for _, repo := range repos {
		dir := repo.RepoDirName
		if repo.RepositoryID == "" || repositories[repo.RepositoryID] || !dirName.MatchString(dir) || dirs[dir] ||
			strings.ContainsAny(repo.RepoURL+repo.Branch, "\x00\r\n|,") || strings.HasPrefix(repo.Branch, "-") {
			return invalid("duplicate repository or invalid clone location")
		}
		repositories[repo.RepositoryID] = true
		dirs[dir] = true
	}
	return nil
}

func (s *Service) newProject(ctx context.Context, user string, in api.ProjectInput) (store.Project, error) {
	if strings.TrimSpace(user) == "" {
		return store.Project{}, unauthorized()
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validRequest(in.RequestID, in.Name) {
		return store.Project{}, invalid("expected request UUID and project name")
	}
	if in.Icon != nil && !validIcon(*in.Icon) {
		return store.Project{}, invalid("invalid project icon")
	}
	signature := digest(in)
	if found, ok, err := s.store.Existing(ctx, user, in.RequestID); err != nil || ok {
		if ok && signature != found.Digest {
			return store.Project{}, conflict("request ID reused for a different project")
		}
		return found, err
	}
	repos, err := s.snapshot(in.Repos)
	if err != nil {
		return store.Project{}, err
	}
	project := store.Project{ID: uuid.NewString(), Icon: in.Icon, Owner: user, RequestID: in.RequestID, Digest: signature, Name: in.Name,
		DefaultSpaceID: uuid.NewString(), Repos: repos}
	root := store.TaskSpace{TaskID: uuid.NewString(), Kind: workspaceapi.WorkspaceDefault, ID: project.DefaultSpaceID, ProjectID: project.ID, RequestID: store.DefaultRequest, Digest: signature,
		Name: project.Name, Ready: len(repos) == 0, Repos: make([]api.Repo, 0, len(repos))}
	for _, r := range repos {
		root.Repos = append(root.Repos, api.Repo{RepositoryID: r.RepositoryID, Name: r.Name, RepoDirName: r.RepoDirName, Branch: r.Branch})
	}
	var created store.Project
	err = s.publish(ctx, root.Repos, func(tx context.Context) error {
		var err error
		created, err = s.store.Create(tx, project, root)
		return err
	})
	// Only the publisher starts checkout. Replaying the creation key returns
	// current progress, including any branch corrections made since creation.
	if err == nil && created.ID == project.ID && !root.Ready {
		_, err = s.prepare(ctx, created, store.TaskSpace{}, &root, nil)
	}
	return created, err
}

// project authorizes the actor before any workspace or sandbox operation.
// The persisted owner binds the project to its runtime for the whole operation.
func (s *Service) project(ctx context.Context, actor, projectID string) (store.Project, error) {
	if strings.TrimSpace(actor) == "" {
		return store.Project{}, unauthorized()
	}
	if strings.TrimSpace(projectID) == "" {
		return store.Project{}, invalid("project ID is required")
	}
	project, err := s.store.Project(ctx, actor, projectID)
	return project, lookupError(err)
}

func (s *Service) space(ctx context.Context, project store.Project, id string) (store.TaskSpace, error) {
	if id == "" {
		id = project.DefaultSpaceID
	}
	sp, err := s.store.Space(ctx, project.ID, id)
	if err == nil && sp.RemovalID != "" {
		return store.TaskSpace{}, conflict("workspace removal in progress")
	}
	return sp, lookupError(err)
}

func spaceView(t store.TaskSpace) api.Space {
	var sourceID string
	if t.Kind == workspaceapi.WorkspaceIsolated {
		sourceID = t.SourceSpaceID
	}
	return api.Space{ID: t.ID, Name: t.Name, ProjectID: t.ProjectID, SourceSpaceID: sourceID, Ready: t.Ready && t.RemovalID == "", Repos: t.Repos,
		TaskID: t.TaskID, Kind: t.Kind, Revision: t.Revision, RemovalPending: t.RemovalID != ""}
}

func (s *Service) views(ctx context.Context, rows []store.Project) ([]api.Project, error) {
	list := make([]api.Project, len(rows))
	ids := make([]string, len(rows))
	indexes := map[string]int{}
	for i, project := range rows {
		ids[i] = project.ID
		indexes[project.ID] = i
		list[i] = api.Project{ID: project.ID, Icon: project.Icon, Revision: project.Revision, SetupScripts: project.SetupScripts, Name: project.Name, DefaultSpaceID: project.DefaultSpaceID, Spaces: []api.Space{}}
	}
	if s.activeAccount != nil {
		enabled, err := s.store.CollaborativeIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range list {
			list[i].Collaborative = enabled[list[i].ID]
		}
	}
	spaces, err := s.store.Spaces(ctx, ids)
	if err != nil {
		return nil, err
	}
	now, err := s.setupClock(ctx, spaces...)
	if err != nil {
		return nil, err
	}
	for _, sp := range spaces {
		exposeSetupProgress(&sp, now)
		project := &list[indexes[sp.ProjectID]]
		project.Spaces = append(project.Spaces, spaceView(sp))
	}
	return list, nil
}

func (s *Service) List(ctx context.Context, user string) ([]api.Project, error) {
	if strings.TrimSpace(user) == "" {
		return nil, unauthorized()
	}
	rows, err := s.store.Projects(ctx, user)
	if err != nil {
		return nil, err
	}
	owned := []api.Project{}
	if len(rows) > 0 {
		owned, err = s.views(ctx, rows)
		if err != nil {
			return nil, err
		}
	}
	shared, err := s.sharedViews(ctx, user, true)
	if err != nil {
		return nil, err
	}
	return append(owned, shared...), nil
}

func (s *Service) CreateProject(ctx context.Context, user string, in api.ProjectInput) (api.Project, error) {
	project, err := s.newProject(ctx, user, in)
	if err != nil {
		return api.Project{}, err
	}
	return s.projectView(ctx, project)
}

// RenameProject changes the owner's display name for the project. Its
// workspaces have independent names, including the default workspace.
func (s *Service) RenameProject(ctx context.Context, user, projectID string, in projectstate.RenameInput) (api.Project, error) {
	project, unlock, err := s.mutate(ctx, user, projectID)
	if err != nil {
		return api.Project{}, err
	}
	defer unlock()
	name := strings.TrimSpace(in.Name)
	if !validName(name) || strings.ContainsAny(in.Name, "\r\n") || in.Revision == nil || *in.Revision < 0 {
		return api.Project{}, invalid("expected a project name and revision")
	}
	if name != project.Name {
		if *in.Revision != project.Revision {
			return api.Project{}, conflict("project changed")
		}
		if err := s.store.RenameProject(ctx, &project, name); err != nil {
			return api.Project{}, err
		}
	}
	return s.projectView(ctx, project)
}

func (s *Service) projectView(ctx context.Context, project store.Project) (api.Project, error) {
	list, err := s.views(ctx, []store.Project{project})
	if err != nil {
		return api.Project{}, err
	}
	return list[0], nil
}

func baseOf(project store.Project, id string) (reporef.SessionRepo, bool) {
	for _, repo := range project.Repos {
		if repo.RepositoryID == id {
			return repo, true
		}
	}
	return reporef.SessionRepo{}, false
}

func spaceRepos(project store.Project, sp store.TaskSpace) ([]reporef.SessionRepo, error) {
	repos := make([]reporef.SessionRepo, 0, len(sp.Repos))
	for _, member := range sp.Repos {
		if !member.Ready {
			continue
		}
		r, ok := baseOf(project, member.RepositoryID)
		if !ok {
			return nil, conflict("workspace references an unknown repository")
		}
		r.Branch, r.Position = member.Branch, len(repos)
		repos = append(repos, r)
	}
	return repos, nil
}

// The project root and task workspaces have distinct persisted identities.
// An isolated copy always has its own directory, even when it shares a task.
func workspaceDir(project store.Project, sp store.TaskSpace) (string, error) {
	root := sp.ID == project.DefaultSpaceID
	if root != (sp.RequestID == store.DefaultRequest) {
		return "", conflict("workspace root does not match project")
	}
	switch sp.Kind {
	case workspaceapi.WorkspaceDefault:
		if root {
			return ".", nil
		}
	case workspaceapi.WorkspaceIsolated:
		if root || sp.SourceSpaceID == "" || sp.SourceSpaceID == sp.ID {
			return "", conflict("invalid isolated workspace")
		}
	default:
		return "", conflict("unknown workspace kind")
	}
	if uuid.Validate(sp.ID) != nil {
		return "", conflict("invalid workspace directory")
	}
	return path.Join(memberDir, sp.ID), nil
}

// Resolve never starts a sandbox. The caller must refuse to start a session
// until the complete workspace reports Ready.
func (s *Service) Resolve(ctx context.Context, actor, projectID, spaceID string) (api.Location, error) {
	project, err := s.executionProject(ctx, actor, projectID, false, true)
	if err != nil {
		return api.Location{}, err
	}
	sp, err := s.space(ctx, project, spaceID)
	if err != nil {
		return api.Location{}, err
	}
	dir, err := workspaceDir(project, sp)
	if err != nil {
		return api.Location{}, err
	}
	repos, err := spaceRepos(project, sp)
	if err != nil {
		return api.Location{}, err
	}
	// Replacement guests bootstrap only confirmed base clones. Pending
	// repositories must never make the whole guest unavailable.
	rootRepos := repos
	if sp.ID != project.DefaultSpaceID {
		rootRepos, err = s.initialRepos(ctx, project)
		if err != nil {
			return api.Location{}, err
		}
	}
	return api.Location{
		ProjectID: project.ID, ProjectOwner: project.Owner, SpaceID: sp.ID,
		TaskID: sp.TaskID, WorkspaceKind: sp.Kind, Dir: dir, Ready: sp.Ready,
		Repos: rootRepos, SpaceRepos: repos,
	}, nil
}

func (s *Service) initialRepos(ctx context.Context, project store.Project) ([]reporef.SessionRepo, error) {
	root, err := s.space(ctx, project, project.DefaultSpaceID)
	if err != nil {
		return nil, err
	}
	return spaceRepos(project, root)
}
