package projects_test

import (
	"context"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

type checkoutCatalog struct {
	*gateway.Sandbox
	installed []string
}

func (c *checkoutCatalog) RefreshProjectGit(_ context.Context, credentials []hostingapi.GitCredential) error {
	c.installed = nil
	for _, credential := range credentials {
		c.installed = append(c.installed, credential.ID)
	}
	return nil
}

func TestRootCheckoutRestoresOnlyConfirmedGitBindings(t *testing.T) {
	for _, first := range []string{"web", "none"} {
		t.Run(first, func(t *testing.T) {
			f := newProjectFixture(t, projectDB(t))
			f.repositories["web"].CredentialID = "first"
			f.repositories["api"].CredentialID = "second"
			guest := &checkoutCatalog{Sandbox: f.sb}
			var expected []string
			var choices []reporef.RepoChoice
			if first == "web" {
				expected = []string{"repo:web"}
				choices = append(choices, reporef.RepoChoice{RepositoryID: "web"})
			}
			choices = append(choices, reporef.RepoChoice{RepositoryID: "api", Branch: "typo"})
			svc := projects.New(f.db, f.repositories, rootCheckoutHook{Client: guest}.acquire, func(id string) (envauth.GitCredentialValue, bool) {
				return envauth.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Host: "https://example.invalid", Secret: "fixture-" + id}, true
			})
			t.Cleanup(svc.Stop)
			project, err := svc.CreateProject(t.Context(), "alice", rootInput(choices...))
			if err != nil || project.Spaces[0].Ready || !slices.Equal(guest.installed, expected) {
				t.Fatalf("failed candidate retained its credentials: %v, %+v, %v", guest.installed, project, err)
			}
			guest.installed = nil
			if err := svc.Validate(t.Context(), "alice", project.ID, guest); err != nil || !slices.Equal(guest.installed, expected) {
				t.Fatalf("partial restore installed wrong catalog: %v, %v", guest.installed, err)
			}
			request(t, httpHandler(svc), "alice", "POST", "/projects/"+project.ID+"/spaces/"+project.DefaultSpaceID+"/retry",
				`{"repos":[{"repositoryId":"api","branch":"main"}]}`, 200, nil)
			if !slices.Equal(guest.installed, append(expected, "repo:api")) {
				t.Fatalf("corrected branch omitted its credentials: %v", guest.installed)
			}
		})
	}
}
