package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	codehosting "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
	repositoryapi "github.com/cocofhu/grasp/plugins/projects/repositories/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func repoGitTestValue(id string) (envauth.GitCredentialValue, bool) {
	values := map[string]envauth.GitCredentialValue{
		"gh":      {EnvKey: envauth.EnvGitHubToken, Secret: "gh-secret", Host: "https://github.com", Login: "octocat"},
		"gl":      {EnvKey: envauth.EnvGitLabToken, Secret: "gl-secret", Host: "https://gitlab.com", Login: "not-github"},
		"ssh":     {EnvKey: envauth.EnvGitSSHPrivateKey, Secret: "SSH\nPRIVATE KEY", KnownHosts: "github.com ssh-ed25519 AAAA"},
		"model":   {EnvKey: envauth.EnvCursorAPIKey, Secret: "model-secret"},
		"empty":   {EnvKey: envauth.EnvGitHubToken, Secret: " ", Host: "https://github.com"},
		"newline": {EnvKey: envauth.EnvGitHubToken, Secret: "token\nother", Host: "https://github.com"},
	}
	v, ok := values[id]
	return v, ok
}

func TestResolveRepoCredentialsScopesEachRepository(t *testing.T) {
	rows, err := ResolveRepoCredentials([]RepoCredential{
		{Repo: "web", URL: "https://github.com/team/web.git", CredentialID: "gh"},
		{Repo: "api", URL: "https://github.com/team/api.git", CredentialID: "gh"},
		{Repo: "ops", URL: "git@github.com:team/ops.git", CredentialID: "ssh"},
		{Repo: "docs", URL: "https://github.com/team/docs.git"},
	}, repoGitTestValue)
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if rows[0].ID != "repo:web" || rows[0].Scope != "https://github.com/team/web" || rows[0].Kind != hostingapi.CredentialGitHubHTTPS {
		t.Fatalf("web = %+v", rows[0])
	}
	if rows[0].Login != "octocat" || rows[2].Login != "" {
		t.Fatalf("GitHub account label = %q, ssh = %q", rows[0].Login, rows[2].Login)
	}
	if rows[1].ID != "repo:api" || rows[1].Scope != "https://github.com/team/api" || rows[1].Secret != "gh-secret" {
		t.Fatalf("one credential shared by two repositories = %+v", rows[1])
	}
	if rows[2].Kind != hostingapi.CredentialSSH || rows[2].KnownHosts == "" || !strings.HasPrefix(rows[2].Scope, "ssh://") && !strings.Contains(rows[2].Scope, "github.com") {
		t.Fatalf("ssh = %+v", rows[2])
	}
}

func TestResolveRepoCredentialsFailsClosed(t *testing.T) {
	cases := []struct {
		name string
		repo RepoCredential
		want error
	}{
		{"gone", RepoCredential{Repo: "r", URL: "https://github.com/a/b", CredentialID: "gone"}, codehosting.ErrRepoCredentialMissing},
		{"model key", RepoCredential{Repo: "r", URL: "https://github.com/a/b", CredentialID: "model"}, codehosting.ErrRepoCredentialMissing},
		{"blank secret", RepoCredential{Repo: "r", URL: "https://github.com/a/b", CredentialID: "empty"}, codehosting.ErrRepoCredentialMissing},
		{"token newline", RepoCredential{Repo: "r", URL: "https://github.com/a/b", CredentialID: "newline"}, codehosting.ErrRepoCredentialToken},
		{"ssh on https", RepoCredential{Repo: "r", URL: "https://github.com/a/b", CredentialID: "ssh"}, codehosting.ErrRepoCredentialProtocol},
		{"token on ssh", RepoCredential{Repo: "r", URL: "git@github.com:a/b.git", CredentialID: "gh"}, codehosting.ErrRepoCredentialProtocol},
		{"other host", RepoCredential{Repo: "r", URL: "https://gitlab.com/a/b", CredentialID: "gh"}, codehosting.ErrRepoCredentialHost},
		{"downgrade", RepoCredential{Repo: "r", URL: "http://github.com/a/b", CredentialID: "gh"}, codehosting.ErrRepoCredentialHost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveRepoCredentials([]RepoCredential{tc.repo}, repoGitTestValue)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	if err := codehosting.CheckRepoCredential("https://github.com/a/b", "gh", nil); !errors.Is(err, codehosting.ErrRepoCredentialMissing) {
		t.Fatalf("missing resolver = %v", err)
	}
}

func TestGitCredentialHostConstrainsRepositoryURL(t *testing.T) {
	for _, host := range []string{"https://git.internal:8443", "http://git.internal:8080"} {
		resolve := func(string) (envauth.GitCredentialValue, bool) {
			return envauth.GitCredentialValue{EnvKey: envauth.EnvGitLabToken, Secret: "private-token", Host: host}, true
		}
		if err := codehosting.CheckRepoCredential(host+"/team/repo.git", "gl", resolve); err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		for _, url := range []string{"https://other.example/team/repo", "https://git.internal:8444/team/repo"} {
			if err := codehosting.CheckRepoCredential(url, "gl", resolve); err == nil {
				t.Fatalf("%s escaped the credential host %s", url, host)
			}
		}
	}
	for _, host := range []string{"", "https://user:token@host"} {
		if err := codehosting.CheckRepoCredential("https://host/team/repo", "gl", func(string) (envauth.GitCredentialValue, bool) {
			return envauth.GitCredentialValue{EnvKey: envauth.EnvGitLabToken, Secret: "private-token", Host: host}, true
		}); err == nil {
			t.Fatalf("credential host %q accepted", host)
		}
	}
}

func TestCloneReposAddsRepositoryAuthorAndCredential(t *testing.T) {
	repositories := map[string]*repositoryapi.Repository{
		"p1": {ID: "p1", RepoURL: "https://github.com/team/web.git", CredentialID: "gh", CommitName: "Bot", CommitEmail: "bot@example.com"},
		"p2": {ID: "p2", RepoURL: "https://github.com/team/api.git"},
	}
	lookup := func(id string) (url, name, email, credentialID string, ok bool) {
		p, ok := repositories[id]
		if !ok {
			return "", "", "", "", false
		}
		return p.RepoURL, p.CommitName, p.CommitEmail, p.CredentialID, true
	}
	repos := []reporef.SessionRepo{
		{RepositoryID: "p1", RepoURL: "https://github.com/team/web.git", RepoDirName: "web", Branch: "main"},
		{RepositoryID: "p2", RepoURL: "https://github.com/team/api.git", Branch: " feature "},
		{RepositoryID: "gone", RepoURL: "https://github.com/team/old.git", RepoDirName: "old"},
		{RepositoryID: "p1", RepoURL: "https://github.com/team/web.git", RepoDirName: "web"},
		{RepositoryID: "bad", RepoURL: "https://github.com/team/x.git", RepoDirName: "../x"},
	}
	specs, creds := CloneReposWithRepositoryAuth(repos, lookup)
	if len(specs) != 3 || specs[0].Name != "web" || specs[0].Branch != "main" || specs[1].Name != "api" || specs[1].Branch != "feature" || specs[2].Name != "old" {
		t.Fatalf("specs = %+v", specs)
	}
	if specs[0].AuthorName != "Bot" || specs[0].AuthorEmail != "bot@example.com" || specs[1].AuthorName != "" || specs[2].AuthorName != "" {
		t.Fatalf("authors = %+v", specs)
	}
	if len(creds) != 1 || creds[0] != (RepoCredential{Repo: "web", URL: "https://github.com/team/web.git", CredentialID: "gh"}) {
		t.Fatalf("creds = %+v", creds)
	}
	if specs, creds := CloneReposWithRepositoryAuth(repos, nil); len(specs) != 3 || creds != nil || specs[0].AuthorName != "" {
		t.Fatalf("without lookup = %+v %+v", specs, creds)
	}
	repositories["p1"].RepoURL = "https://github.com/team/moved.git"
	specs, creds = CloneReposWithRepositoryAuth(repos, lookup)
	if len(specs) != 3 || specs[0].URL != repos[0].RepoURL || specs[0].AuthorName != "" || len(creds) != 0 {
		t.Fatalf("new location supplied a Git identity to the old checkout: %+v %+v", specs, creds)
	}
}
