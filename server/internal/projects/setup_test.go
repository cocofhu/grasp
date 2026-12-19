package projects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/projects/api"
)

func (f *fixture) configure(script string) {
	f.t.Helper()
	var updated api.Project
	request(f.t, f.router, "alice", "PATCH", "/projects/"+f.root.ID+"/setup", api.SetupConfig{RepositoryID: "web", Script: &script}, 200, &updated)
	if updated.SetupScripts["web"] != script {
		f.t.Fatal("setup script was not persisted")
	}
}

func (f *fixture) awaitSetup(id string) api.Setup {
	f.t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	for {
		rows, err := f.service.List(f.t.Context(), "alice")
		if err != nil {
			f.t.Fatal(err)
		}
		for _, project := range rows {
			for _, sp := range project.Spaces {
				if sp.ID != id {
					continue
				}
				job := sp.Repos[0].Setup
				if !sp.Ready || job == nil {
					f.t.Fatal("setup blocked checkout or lost its state")
				}
				if job.State == api.SetupFailed || job.State == api.SetupSucceeded {
					return *job
				}
			}
		}
		select {
		case <-deadline.C:
			f.t.Fatal("setup never finished")
		case <-poll.C:
		}
	}
}

func TestWorktreeSetupIsIndependentAndRetryable(t *testing.T) {
	f := newFixture(t, "web")
	base := filepath.Join(f.workspace, "web")
	write(t, filepath.Join(base, ".env"), "base")
	write(t, filepath.Join(base, ".worktreeinclude"), "# local overrides\n.env\nprice.txt\nmissing\n")
	write(t, filepath.Join(base, "price.txt"), "uncommitted")
	f.configure("test \"$(cat .env)\" = base && echo got-base; echo error >&2; exit 9")
	sp := f.create(api.SpaceInput{Name: "Setup"})
	if !sp.Ready || sp.Repos[0].Setup == nil || sp.Repos[0].Setup.State != api.SetupQueued {
		t.Fatalf("expected immediate checkout with queued job: %+v", sp)
	}
	if job := f.awaitSetup(sp.ID); job.State != api.SetupFailed || job.Copied != 1 || !strings.Contains(job.Log, "got-base") || !strings.Contains(job.Log, "error") || !strings.Contains(job.Log, "Exit code 9") {
		t.Fatalf("unexpected job result: %+v", job)
	}
	if read(t, f.path(sp.ID, "web", "price.txt")) != "100\n" {
		t.Fatal("copied tracked edits")
	}
	write(t, f.path(sp.ID, "web", ".env"), "edited")
	f.configure("test \"$PWD\" = \"$GRASP_WORKTREE_ROOT\"; test \"$PWD\" != \"$GRASP_REPO_ROOT\"; cat .env >> stamp; printf '%05000d' 0; echo done")
	url := f.spaces() + "/" + sp.ID + "/setup"
	for range 2 {
		request(t, f.router, "alice", "POST", url, api.SetupInput{RepositoryID: "web"}, 200, nil)
	}
	if job := f.awaitSetup(sp.ID); job.State != api.SetupSucceeded || !strings.HasSuffix(job.Log, "done\n") || len(job.Log) > 4096 {
		t.Fatalf("unexpected retry state %s, log length %d", job.State, len(job.Log))
	}
	request(t, f.router, "alice", "POST", url, api.SetupInput{RepositoryID: "web"}, 200, nil)
	if read(t, f.path(sp.ID, "web", "stamp")) != "edited" {
		t.Fatal("duplicate command or overwritten .env")
	}
	f.configure("")
	write(t, filepath.Join(base, ".worktreeinclude"), "")
	fresh := f.create(api.SpaceInput{Name: "No command"})
	if fresh.Repos[0].Setup != nil {
		t.Fatal("default checkout executed setup")
	}
}

func TestSetupScopeAndIncludePaths(t *testing.T) {
	f := newFixture(t, "web")
	url := "/projects/" + f.root.ID + "/setup"
	request(t, f.router, "bob", "PATCH", url, api.SetupConfig{RepositoryID: "web", Script: new("echo hello")}, 404, nil)
	for _, in := range []api.SetupConfig{{RepositoryID: "web"}, {RepositoryID: "other", Script: new("pwd")}, {RepositoryID: "web", Script: new(strings.Repeat("x", 8193))}, {RepositoryID: "web", Script: new("bad\x00input")}} {
		request(t, f.router, "alice", "PATCH", url, in, 400, nil)
	}
	request(t, f.router, "alice", "POST", f.spaces()+"/"+f.root.DefaultSpaceID+"/setup", api.SetupInput{RepositoryID: "web"}, 400, nil)
	base := filepath.Join(f.workspace, "web")
	if err := os.Symlink(filepath.Join(base, "price.txt"), filepath.Join(base, ".env")); err != nil {
		t.Fatal(err)
	}
	for _, unsafe := range []string{"../web/.env", ".env", "/etc", ".git/config", "*.env"} {
		write(t, filepath.Join(base, ".worktreeinclude"), unsafe)
		sp := f.create(api.SpaceInput{Name: "Unsafe path"})
		if !sp.Ready || sp.Repos[0].Setup == nil || sp.Repos[0].Setup.State != api.SetupFailed {
			t.Fatalf("unsafe path %q should fail only initialization", unsafe)
		}
		if _, err := os.Lstat(f.path(sp.ID, "web", ".env")); !os.IsNotExist(err) {
			t.Fatal("unexpected included file")
		}
	}
}
