package resident

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"path"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func serviceRepoLookup(repositories ...repositoryapi.Repository) func(string) (url, name, email, credentialID string, ok bool) {
	byID := map[string]*repositoryapi.Repository{}
	for i := range repositories {
		byID[repositories[i].ID] = &repositories[i]
	}
	return func(id string) (url, name, email, credentialID string, ok bool) {
		p, ok := byID[id]
		if !ok {
			return "", "", "", "", false
		}
		return p.RepoURL, p.CommitName, p.CommitEmail, p.CredentialID, true
	}
}

func TestRepoCredentialsStageEachRepository(t *testing.T) {
	db := newTestDB(t)
	acp, port := fakeACPServer(t)
	defer acp.Close()
	ds := &dockerState{acpPort: port}
	s := newSandboxService(t, db, ds)
	s.gitCredential = serviceGitValue
	s.repository = serviceRepoLookup(repositoryapi.Repository{ID: "p-web", RepoURL: "https://github.com/team/web.git", CredentialID: "gh", CommitName: "Bot", CommitEmail: "bot@example.com"}, repositoryapi.Repository{ID: "p-api", RepoURL: "https://github.com/team/api.git", CredentialID: "gh"})
	repos := []reporef.SessionRepo{
		{RepositoryID: "p-web", RepoURL: "https://github.com/team/web.git", RepoDirName: "web"},
		{RepositoryID: "p-api", RepoURL: "https://github.com/team/api.git", RepoDirName: "api"},
	}
	store := sandboxrecords.NewBundles(db, databasetest.S3Bucket(t))
	s.mgr = gateway.NewManager(ds.fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, InjectStore: store, InjectAdvertise: func() string { return "http://control.example" }, WorkspaceDir: "/root/workspace"})
	row, err := s.ProjectSandbox(t.Context(), "alice", "git-stage", repos)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WaitReady(t.Context(), row.ID, nil); err != nil {
		t.Fatal(err)
	}
	var saved sandboxschema.Sandbox
	if err := db.First(&saved, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "running" {
		t.Fatalf("sandbox failed: %s %s", saved.Status, saved.Error)
	}
	defer func() { _ = s.Destroy(context.Background(), row.ID) }()
	env := ds.fg.LastCreateEnv()
	if env["GITHUB_TOKEN"] != "" || env["GITLAB_TOKEN"] != "" {
		t.Fatal("catalog secrets leaked into env")
	}
	if env["GIT_REPOS"] != "web|https://github.com/team/web.git,api|https://github.com/team/api.git" {
		t.Fatalf("GIT_REPOS = %q", env["GIT_REPOS"])
	}
	var authors []struct{ Name, UserName, UserEmail string }
	if err := json.Unmarshal([]byte(env[gateway.EnvRepoAuthors]), &authors); err != nil || len(authors) != 1 || authors[0].Name != "web" || authors[0].UserName != "Bot" || authors[0].UserEmail != "bot@example.com" {
		t.Fatalf("authors = %+v, err=%v", authors, err)
	}
	part := strings.Split(strings.Split(env["SANDBOX_INJECT"], ",")[0], "|")[0]
	token := strings.TrimPrefix(env["SANDBOX_INJECT_HEADERS"], "Authorization: Bearer ")
	blob, err := store.Read(t.Context(), strings.TrimSuffix(path.Base(part), ".tgz"), token)
	if err != nil {
		t.Fatal("missing authorization stage")
	}
	gz, err := gzip.NewReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[hdr.Name] = string(body)
	}
	var catalog []struct {
		ID    string `json:"id"`
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal([]byte(files["git/manifest.json"]), &catalog); err != nil || len(catalog) != 2 || catalog[0].ID != "repo:web" || catalog[0].Scope != "https://github.com/team/web" || catalog[1].ID != "repo:api" || strings.TrimSpace(files["git/0.secret"]) != "selected-gh-token" || strings.TrimSpace(files["git/1.secret"]) != "selected-gh-token" {
		t.Fatalf("repository credentials not staged: %+v %v", catalog, err)
	}
}

func TestRepoCredentialFailureBlocksSandboxStart(t *testing.T) {
	db := newTestDB(t)
	ds := &dockerState{}
	s := newSandboxService(t, db, ds)
	s.gitCredential = serviceGitValue
	s.repository = serviceRepoLookup(repositoryapi.Repository{ID: "p", RepoURL: "https://github.com/team/web.git", CredentialID: "gone"})
	repos := []reporef.SessionRepo{{RepositoryID: "p", RepoURL: "https://github.com/team/web.git", RepoDirName: "web"}}
	row, err := s.ProjectSandbox(t.Context(), "alice", "git-invalid", repos)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WaitReady(t.Context(), row.ID, nil); err == nil {
		t.Fatal("unexpected success")
	}
	var saved sandboxschema.Sandbox
	if err := db.First(&saved, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "error" || !strings.Contains(saved.Error, "web") || len(ds.fg.LastCreateEnv()) != 0 {
		t.Fatalf("invalid repository credential did not fail before create: %+v", saved)
	}
}
