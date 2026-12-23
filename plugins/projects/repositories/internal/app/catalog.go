package app

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/repositories/internal/store"
)

type Service struct {
	store         *store.Store
	gitCredential envauth.GitCredentialFunc
	lifecycle     api.Lifecycle
}

func New(store *store.Store, resolve envauth.GitCredentialFunc, lifecycle api.Lifecycle) *Service {
	return &Service{store: store, gitCredential: resolve, lifecycle: lifecycle}
}

// SetGitCredentialResolver wires credential resolution for catalog saves.
func (s *Service) SetGitCredentialResolver(resolve envauth.GitCredentialFunc) {
	s.gitCredential = resolve
}

func inputError(status int, code apperr.Code, message string) error {
	return apperr.New(status, code, message, nil)
}

var repoDirPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validRepoURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(raw, "https://"), strings.HasPrefix(raw, "http://"),
		strings.HasPrefix(raw, "ssh://"), strings.HasPrefix(raw, "git://"):
		return len(raw) > len("https://")
	case strings.HasPrefix(raw, "git@"):
		return strings.Contains(raw, ":")
	}
	return false
}

func normalizeInput(in api.Input) (api.Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.RepoURL = strings.TrimSpace(in.RepoURL)
	in.DefaultBranch = strings.TrimSpace(in.DefaultBranch)
	in.RepoDirName = strings.TrimSpace(in.RepoDirName)
	in.CredentialID = strings.TrimSpace(in.CredentialID)
	in.CommitName = strings.TrimSpace(in.CommitName)
	in.CommitEmail = strings.TrimSpace(in.CommitEmail)

	if in.Name == "" {
		return in, inputError(http.StatusBadRequest, projectscodes.NameRequired, "repository name is required")
	}
	if len([]rune(in.Name)) > 80 {
		return in, inputError(http.StatusBadRequest, projectscodes.NameTooLong, "repository name exceeds 80 characters")
	}
	if !validRepoURL(in.RepoURL) {
		return in, inputError(http.StatusBadRequest, projectscodes.RepoURLInvalid, "repository URL must start with https://, ssh:// or git@")
	}
	if strings.ContainsAny(in.DefaultBranch, " |,") {
		return in, inputError(http.StatusBadRequest, projectscodes.BranchInvalid, "branch name must not contain spaces, | or ,")
	}
	if in.RepoDirName == "" {
		in.RepoDirName = reporef.RepoNameFromURL(in.RepoURL)
	}
	if in.RepoDirName != "" && (!repoDirPattern.MatchString(in.RepoDirName) || in.RepoDirName == "." || in.RepoDirName == "..") {
		return in, inputError(http.StatusBadRequest, projectscodes.RepoDirInvalid, "directory name may contain only letters, digits, '.', '_' and '-'")
	}
	if len([]rune(in.CommitName)) > 120 || strings.ContainsAny(in.CommitName, "<>\r\n\x00") {
		return in, inputError(http.StatusBadRequest, projectscodes.CommitNameInvalid, "commit author name must be at most 120 characters without <, > or line breaks")
	}
	if in.CommitEmail != "" && !commitEmailPattern.MatchString(in.CommitEmail) {
		return in, inputError(http.StatusBadRequest, projectscodes.CommitEmailInvalid, "commit email address is invalid")
	}
	return in, nil
}

var commitEmailPattern = regexp.MustCompile(`^[^\s<>@]+@[^\s<>@]+$`)

// checkCredential rejects a credential that cannot authorize the repository's
// URL: unknown or revoked, a token on an SSH address or the reverse, or a
// token for another host.
func (s *Service) checkCredential(in api.Input) error {
	if in.CredentialID == "" {
		return nil
	}
	if s.gitCredential == nil {
		return inputError(http.StatusServiceUnavailable, agentcodes.CredentialUnavailable, "credential service is unavailable")
	}
	if err := codehosting.CheckRepoCredential(in.RepoURL, in.CredentialID, s.gitCredential); err != nil {
		return apperr.Wrap(err, http.StatusBadRequest, repoCredentialCode(err), "repository credential cannot be used", nil)
	}
	return nil
}

func repoCredentialCode(err error) apperr.Code {
	switch {
	case errors.Is(err, codehosting.ErrRepoCredentialMissing):
		return agentcodes.CredentialMissing
	case errors.Is(err, codehosting.ErrRepoCredentialToken):
		return agentcodes.CredentialTokenInvalid
	case errors.Is(err, codehosting.ErrRepoCredentialProtocol):
		return agentcodes.CredentialProtocolMismatch
	case errors.Is(err, codehosting.ErrRepoCredentialHost):
		return agentcodes.CredentialHostMismatch
	default:
		return agentcodes.CredentialInvalid
	}
}

func applyRepositoryInput(p *store.Repository, in api.Input) {
	p.Name = in.Name
	p.Description = in.Description
	p.RepoURL = in.RepoURL
	p.DefaultBranch = in.DefaultBranch
	p.RepoDirName = in.RepoDirName
	p.CredentialID = in.CredentialID
	p.CommitName = in.CommitName
	p.CommitEmail = in.CommitEmail
}

// List returns repositories, most recently used first.
func (s *Service) List() ([]api.Repository, error) {
	rows, err := s.store.List()
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].LastUsedAt, rows[j].LastUsedAt
		switch {
		case a != nil && b != nil && !a.Equal(*b):
			return a.After(*b)
		case a != nil && b == nil:
			return true
		case a == nil && b != nil:
			return false
		}
		return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
	})
	if rows == nil {
		return nil, nil
	}
	out := make([]api.Repository, len(rows))
	for i, row := range rows {
		out[i] = api.Repository(row)
	}
	return out, nil
}

// Get reads a repository and maps a missing record to the catalog's coded error.
func (s *Service) Get(id string) (*api.Repository, error) {
	row, err := s.get(id)
	if err != nil {
		return nil, err
	}
	value := api.Repository(row)
	return &value, nil
}

func (s *Service) get(id string) (store.Repository, error) {
	row, found, err := s.store.Get(strings.TrimSpace(id))
	if err != nil {
		return store.Repository{}, err
	}
	if !found {
		return store.Repository{}, inputError(http.StatusNotFound, projectscodes.RepositoryNotFound, "repository not found")
	}
	return row, nil
}

func (s *Service) Lookup(id string) (api.Repository, bool, error) {
	row, found, err := s.store.Get(id)
	return api.Repository(row), found, err
}

func (s *Service) NameTaken(name, exceptID string) bool { return s.store.NameTaken(name, exceptID) }

func (s *Service) Exists(id string) (bool, error) { return s.store.Exists(id) }

// Create stores a new repository.
func (s *Service) Create(in api.Input, user string) (*api.Repository, error) {
	in, err := normalizeInput(in)
	if err != nil {
		return nil, err
	}
	if s.NameTaken(in.Name, "") {
		return nil, inputError(http.StatusConflict, projectscodes.NameTaken, "a repository with this name already exists")
	}
	if err := s.checkCredential(in); err != nil {
		return nil, err
	}
	p := store.Repository{ID: uuid.NewString(), CreatedBy: user}
	applyRepositoryInput(&p, in)
	if err := s.store.Create(&p); err != nil {
		return nil, err
	}
	value := api.Repository(p)
	return &value, nil
}

// Update replaces a repository's editable fields.
func (s *Service) Update(id string, in api.Input) (*api.Repository, error) {
	saved, err := s.get(id)
	if err != nil {
		return nil, err
	}
	in, err = normalizeInput(in)
	if err != nil {
		return nil, err
	}
	if s.NameTaken(in.Name, saved.ID) {
		return nil, inputError(http.StatusConflict, projectscodes.NameTaken, "a repository with this name already exists")
	}
	if err := s.checkCredential(in); err != nil {
		return nil, err
	}
	applyRepositoryInput(&saved, in)
	if err := s.store.Save(&saved); err != nil {
		return nil, err
	}
	value := api.Repository(saved)
	return &value, nil
}

// Delete rejects removal of any repository still needed for a project restore.
func (s *Service) Delete(ctx context.Context, id, user string) error {
	if s.lifecycle == nil {
		return errors.New("repository lifecycle is not configured")
	}
	return s.lifecycle.RemoveRepository(ctx, id, user)
}

// PublishReferences rechecks the selected repositories under the same lock as deletion.
func (s *Service) PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error {
	if s.lifecycle == nil {
		return errors.New("repository lifecycle is not configured")
	}
	return s.lifecycle.PublishReferences(ctx, ids, publish)
}

// Snapshot preserves repository order and the caller's branch choices.
func (s *Service) Snapshot(choices []reporef.RepoChoice) ([]reporef.SessionRepo, error) {
	out := make([]reporef.SessionRepo, 0, len(choices))
	for i, c := range choices {
		p, err := s.Get(c.RepositoryID)
		if err != nil {
			return nil, err
		}
		out = append(out, fromRepository(p, c.Branch, i))
	}
	if err := ValidateSessionRepos(out); err != nil {
		return nil, err
	}
	return out, nil
}

// Touch records when a repository last started a session.
func (s *Service) Touch(id string) { s.store.Touch(id) }
