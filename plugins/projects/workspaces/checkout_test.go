package projects_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

func TestWorkspaceRepositorySelection(t *testing.T) {
	f := newFixture(t, "web")
	// Exercise the public route. A missing repos property and [] must
	// remain distinct throughout request decoding and idempotent replay.
	in := map[string]any{"requestId": uuid.NewString(), "name": "Inherited", "branch": "topic"}
	create := func() api.Space {
		t.Helper()
		var sp api.Space
		request(t, f.router, "alice", "POST", f.spaces(), in, 200, &sp)
		return sp
	}
	inherited := create()
	if !inherited.Ready || len(inherited.Repos) != 1 || inherited.Repos[0].RepositoryID != "web" || inherited.Repos[0].Branch != "topic" {
		t.Fatalf("missing selection: %+v", inherited)
	}
	if retry := create(); retry.ID != inherited.ID {
		t.Fatal("retry created another workspace")
	}
	in["repos"] = []api.Pick{}
	request(t, f.router, "alice", "POST", f.spaces(), in, 409, nil)
	in["requestId"], in["name"] = uuid.NewString(), "Empty"
	empty := create()
	if !empty.Ready || len(empty.Repos) != 0 || empty.ID == inherited.ID {
		t.Fatalf("explicit empty selection: %+v", empty)
	}
}

func TestGeneratedBranchesAndNestedStartPoints(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	main := f.git(base, "rev-parse", "main")
	f.git(base, "switch", "-c", "development")
	f.commit("", "web", "101")
	f.git(base, "branch", "qa-fix/docs")
	f.git(base, "branch", "qa-fix-2")
	in := api.SpaceInput{Name: "  QA :: fix... /  ", RequestID: uuid.NewString()}
	child := f.create(in)
	if !child.Ready || !child.Repos[0].AutoBranch || child.Repos[0].Branch != "qa-fix-3" || child.Repos[0].BaseSHA != main {
		t.Fatalf("generated branch or main base: %+v", child)
	}
	parentSHA := f.commit(child.ID, "web", "102")
	if repeated := f.create(in); repeated.ID != child.ID || repeated.Repos[0].Branch != "qa-fix-3" {
		t.Fatalf("repeated creation: %+v", repeated)
	}
	receipt, err := f.sb.PrepareWorktree(t.Context(), worktree.CheckoutInput{
		Tree:       worktree.Tree{SpaceID: child.ID, RepoDir: "web", URL: f.repositories["web"].RepoURL, Branch: "qa-fix"},
		AutoBranch: true,
	})
	if err != nil || receipt.Error != "" || receipt.Branch != "qa-fix-3" || receipt.BaseSHA != main {
		t.Fatalf("lost checkout response did not recover: %+v, %v", receipt, err)
	}
	for _, tc := range []struct{ name, ref, want string }{
		{"?? :: .*", "", main},
		{"Répéter", "qa-fix-3", parentSHA},
		{strings.Repeat("ø", 160), parentSHA, parentSHA},
	} {
		nested := f.create(api.SpaceInput{Name: tc.name, SourceSpaceID: child.ID, Repos: []api.Pick{{RepositoryID: "web", BaseRef: tc.ref}}})
		if !nested.Ready || nested.Repos[0].BaseSHA != tc.want || nested.Repos[0].Branch == "" {
			t.Fatalf("nested start point: %+v", nested)
		}
		f.git(base, "check-ref-format", "--branch", nested.Repos[0].Branch)
	}
	if f.git(f.path(child.ID, "web"), "rev-parse", "HEAD") != parentSHA {
		t.Fatal("nested creation moved the parent")
	}
}

func TestDefaultPrefersTrackingMainThenConfiguredBranch(t *testing.T) {
	f := newFixture(t, "web")
	base := f.path("", "web")
	old := f.git(base, "rev-parse", "origin/main")
	f.git(base, "switch", "-c", "trunk")
	trunk := f.commit("", "web", "201")
	f.git(base, "branch", "-D", "main")
	f.repositories["web"].DefaultBranch = "trunk"
	first := f.create(api.SpaceInput{Name: "Tracking"})
	if !first.Ready || first.Repos[0].BaseSHA != old {
		t.Fatalf("did not prefer origin/main: %+v", first)
	}
	f.git(base, "update-ref", "-d", "refs/remotes/origin/main")
	f.git(base, "tag", "main", old)
	nested := f.create(api.SpaceInput{Name: "Fallback", SourceSpaceID: first.ID})
	if !nested.Ready || nested.Repos[0].BaseSHA != trunk {
		t.Fatalf("did not fall back to repository default: %+v", nested)
	}
}

func TestOptionalRepositoryReadinessAndRecovery(t *testing.T) {
	f := newFixture(t, "web", "api")
	in := api.SpaceInput{RequestID: uuid.NewString(), Name: "Mixed", Repos: []api.Pick{
		{RepositoryID: "api", Required: new(false), BaseRef: "missing"},
		{RepositoryID: "web", Branch: "selected"},
	}}
	child := f.create(in)
	if !child.Ready || child.Repos[0].Ready || child.Repos[0].Error != "missingBase" || child.Repos[1].Branch != "selected" || child.Repos[1].AutoBranch {
		t.Fatalf("mixed status: %+v", child)
	}
	replay := f.create(in)
	if replay.Repos[0].Required == nil || *replay.Repos[0].Required {
		t.Fatalf("optional setting lost on replay: %+v", replay)
	}
	loc, err := f.service.Resolve(t.Context(), "alice", f.root.ID, child.ID)
	if err != nil || !loc.Ready || len(loc.SpaceRepos) != 1 || loc.SpaceRepos[0].RepositoryID != "web" || loc.SpaceRepos[0].Position != 0 {
		t.Fatalf("session would see missing repository: %+v, %v", loc, err)
	}
	nested := f.create(api.SpaceInput{Name: "Nested", SourceSpaceID: child.ID})
	if !nested.Ready || len(nested.Repos) != 1 || nested.Repos[0].RepositoryID != "web" {
		t.Fatalf("inherited failed checkout: %+v", nested)
	}
	retry := f.spaces() + "/" + child.ID + "/retry"
	var ready api.Space
	request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"api","baseRef":""}]}`, 200, &ready)
	if !ready.Ready || !ready.Repos[0].Ready || ready.Repos[0].Branch != "mixed" {
		t.Fatalf("optional retry: %+v", ready)
	}
	for _, required := range []*bool{nil, new(true), new(false)} {
		picks := []api.Pick{{RepositoryID: "api", Required: required, BaseRef: "missing"}}
		if required == nil || *required {
			picks = append(picks, api.Pick{RepositoryID: "web", Required: new(false)})
		}
		paused := f.create(api.SpaceInput{Name: "Paused", Repos: picks})
		if paused.Ready || paused.Repos[0].Error != "missingBase" {
			t.Fatalf("required failure or no successes must pause: %+v", paused)
		}
		if len(picks) == 1 {
			request(t, f.router, "alice", "POST", f.spaces()+"/"+paused.ID+"/retry", `{"exclude":["api"]}`, 400, nil)
		}
	}
}

func TestExcludeAndSelectiveRetryKeepSuccessfulWorktrees(t *testing.T) {
	f := newFixture(t, "web", "api")
	in := api.SpaceInput{Name: "Group", RequestID: uuid.NewString(), Repos: []api.Pick{
		{RepositoryID: "web"}, {RepositoryID: "api", BaseRef: "later"}, {RepositoryID: "extra", BaseRef: "later"},
	}}
	child := f.create(in)
	if child.Ready || !child.Repos[0].Ready || child.Repos[1].Ready || child.Repos[2].Ready {
		t.Fatalf("expected partial selection: %+v", child)
	}
	local := filepath.Join(f.path(child.ID, "web"), "work-in-progress")
	write(t, local, "preserve me")
	f.git(f.path("", "api"), "branch", "later")
	remote := f.git(f.workspace, "ls-remote", "--get-url", f.repositories["extra"].RepoURL)
	f.git(remote, "branch", "later")
	retry := f.spaces() + "/" + child.ID + "/retry"
	for _, bad := range []string{
		`{"exclude":["web"]}`, `{"exclude":["unknown"]}`, `{"exclude":["extra","extra"]}`,
		`{"exclude":["api"],"repos":[{"repositoryId":"api"}]}`,
	} {
		request(t, f.router, "alice", "POST", retry, bad, 400, nil)
	}
	var partial api.Space
	request(t, f.router, "alice", "POST", retry, `{"repos":[{"repositoryId":"api"}]}`, 200, &partial)
	if partial.Ready || !partial.Repos[1].Ready || partial.Repos[2].Error != "missingBase" {
		t.Fatalf("unselected failure was retried: %+v", partial)
	}
	// Exclusion changes only the selected members and works with the sandbox offline.
	offline := httpHandler(projects.New(f.db, f.repositories, nil, nil))
	var ready api.Space
	request(t, offline, "alice", "POST", retry, `{"exclude":["extra"]}`, 200, &ready)
	if !ready.Ready || ready.ID != child.ID || len(ready.Repos) != 2 || read(t, local) != "preserve me" {
		t.Fatalf("exclude: %+v", ready)
	}
	if err := projects.NewRepositoryReferences(f.db).CheckRepositoryRemoval(t.Context(), "extra", "alice"); err != nil {
		t.Fatalf("stale reference after exclusion: %v", err)
	}
	if replay := f.create(in); !replay.Ready || replay.ID != ready.ID || len(replay.Repos) != 2 {
		t.Fatalf("replay resurrected excluded member: %+v", replay)
	}
}

func TestLostCheckoutReceiptNeverOrphansAWorktree(t *testing.T) {
	for _, lose := range []int{1, 2} {
		f := newFixture(t, "web", "api")
		calls := 0
		reset := f.commands.Set(func(ctx context.Context, _ string, stdin io.Reader) ([]byte, error) {
			cmd := exec.CommandContext(ctx, "python3", "-s")
			cmd.Stdin = stdin
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
			out, err := cmd.CombinedOutput()
			calls++
			if calls <= lose {
				return nil, io.ErrUnexpectedEOF
			}
			return out, err
		})
		child := f.create(api.SpaceInput{Name: "Network", Repos: []api.Pick{{RepositoryID: "web", BaseRef: "main"}, {RepositoryID: "api"}}})
		reset()
		if lose == 1 {
			if !child.Ready || !child.Repos[0].Ready {
				t.Fatal("lost receipt not recovered")
			}
			continue
		}
		if child.Ready || child.Repos[0].Error != "unavailable" {
			t.Fatal("uncertain checkout marked ready")
		}
		route := f.spaces() + "/" + child.ID + "/retry"
		request(t, f.router, "alice", "POST", route, api.RetryInput{Exclude: []string{"web"}}, 409, nil)
		request(t, f.router, "alice", "POST", route, `{"repos":[{"repositoryId":"web","baseRef":"release"}]}`, 409, nil)
		var ready api.Space
		request(t, f.router, "alice", "POST", route, api.RetryInput{}, 200, &ready)
		if !ready.Ready || len(ready.Repos) != 2 || ready.Repos[0].Branch != "network" || ready.Repos[0].BaseRef != "main" {
			t.Fatal("receipt could not be reattached")
		}
	}
}

func TestLostCheckoutReceiptAfterMovedRestore(t *testing.T) {
	f := newFixture(t, "web")
	ctx := t.Context()
	base := f.path("", "web")
	start := f.git(base, "rev-parse", "main")
	f.git(base, "branch", "draft") // Git will publish draft-2 before the reply is lost.
	client := rootCheckoutHook{Client: f.sb, lose: true}
	creator := projects.New(f.db, f.repositories, client.acquire, nil)
	t.Cleanup(creator.Stop)
	child, err := creator.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{
		RequestID: uuid.NewString(), Name: "Draft", Repos: []api.Pick{{RepositoryID: "web", BaseRef: "main"}},
	})
	if err != nil || child.Ready || child.Repos[0].Error != "unavailable" {
		t.Fatalf("expected an unconfirmed checkout: %+v %v", child, err)
	}
	original := f.path(child.ID, "web")
	meta := f.git(original, "rev-parse", "--absolute-git-dir")
	link, backlink := read(t, filepath.Join(original, ".git")), read(t, filepath.Join(meta, "gitdir"))
	write(t, filepath.Join(original, "draft.txt"), "unfinished")
	if err := f.service.Validate(ctx, "alice", f.root.ID, f.sb.WorktreePreflight()); err != nil {
		t.Fatal(err)
	}
	coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
	if err := f.service.Validate(ctx, "alice", f.root.ID, f.sb); err != nil {
		t.Fatal(err)
	}

	local := f.path(child.ID, "web")
	localMeta := filepath.Join(f.path("", "web"), ".git", "worktrees", filepath.Base(meta))
	route := f.spaces() + "/" + child.ID + "/retry"
	request(t, f.router, "alice", "POST", route, `{"repos":[{"repositoryId":"web","branch":"other"}]}`, 409, nil)
	if read(t, filepath.Join(local, ".git")) != link || read(t, filepath.Join(localMeta, "gitdir")) != backlink {
		t.Fatal("checking for an existing checkout rewrote the restored links")
	}

	t.Run("damaged receipt", func(t *testing.T) {
		marker := filepath.Join(localMeta, "grasp.json")
		receipt := read(t, marker)
		var record map[string]any
		if err := json.Unmarshal([]byte(receipt), &record); err != nil {
			t.Fatal(err)
		}
		record["skipped"] = false
		broken, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		write(t, marker, string(broken))
		defer write(t, marker, receipt)
		var rejected api.Space
		request(t, f.router, "alice", "POST", route, api.RetryInput{}, 200, &rejected)
		if rejected.Ready || rejected.Repos[0].Error == "" || read(t, filepath.Join(local, ".git")) != link ||
			read(t, filepath.Join(localMeta, "gitdir")) != backlink {
			t.Fatalf("invalid receipt accepted or restored links changed: %+v", rejected)
		}
	})

	var ready api.Space
	request(t, f.router, "alice", "POST", route, api.RetryInput{}, 200, &ready)
	if !ready.Ready || ready.Repos[0].Branch != "draft-2" || ready.Repos[0].BaseSHA != start {
		t.Fatalf("original checkout did not recover: %+v", ready)
	}
	if f.git(local, "rev-parse", "--absolute-git-dir") != localMeta || f.git(local, "branch", "--show-current") != "draft-2" ||
		strings.TrimSpace(read(t, filepath.Join(localMeta, "gitdir"))) != filepath.Join(local, ".git") ||
		read(t, filepath.Join(local, "draft.txt")) != "unfinished" {
		t.Fatal("retry failed to reattach the restored checkout with its draft")
	}
	if read(t, filepath.Join(original, ".git")) != link || read(t, filepath.Join(meta, "gitdir")) != backlink {
		t.Fatal("retry changed the original checkout")
	}
}

func TestInterruptedRetryCannotOrphanCheckout(t *testing.T) {
	for _, mode := range []string{"all", "selected"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t, "web", "api")
			child := f.create(api.SpaceInput{Name: "Work", Repos: []api.Pick{
				{RepositoryID: "web"}, {RepositoryID: "api", BaseRef: "later", Required: new(false)},
			}})
			if !child.Ready || child.Repos[1].Error != "missingBase" {
				t.Fatalf("expected an optional, failed checkout: %+v", child)
			}
			var input api.RetryInput
			if mode == "all" {
				f.git(f.path("", "api"), "branch", "later")
			} else {
				input.Repos = []api.RetryPick{{RepositoryID: "api", BaseRef: new("main")}}
			}

			// Cancel after Git creates the checkout, before the database can
			// commit its receipt. The previous failure no longer proves absence.
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			restore := f.commands.Set(func(ctx context.Context, _ string, stdin io.Reader) ([]byte, error) {
				cmd := exec.CommandContext(ctx, "python3", "-s")
				cmd.Stdin = stdin
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
				out, err := cmd.CombinedOutput()
				cancel()
				return out, err
			})
			_, err := f.service.Retry(ctx, "alice", f.root.ID, child.ID, input)
			restore()
			if err == nil {
				t.Fatal("expected the checkout transaction to abort")
			}
			local := f.path(child.ID, "api", "price.txt")
			if read(t, local) != "100\n" {
				t.Fatal("retry never created a checkout")
			}
			write(t, local, "unsaved")
			router := httpHandler(projects.New(f.db, f.repositories, f.acquire, nil))
			path := f.spaces() + "/" + child.ID + "/retry"
			request(t, router, "alice", "POST", path, `{"exclude":["api"]}`, 409, nil)
			request(t, router, "alice", "POST", path, `{"repos":[{"repositoryId":"api","branch":"other"}]}`, 409, nil)
			var ready api.Space
			request(t, router, "alice", "POST", path, "{}", 200, &ready)
			if !ready.Ready || !ready.Repos[1].Ready || read(t, local) != "unsaved" {
				t.Fatalf("lost the checkout on recovery: %+v", ready)
			}
		})
	}
}

func TestCheckoutReservationReleasesTransactionAndFencesOtherControllers(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature"})
	db, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	first, other := store.New(f.db), store.New(f.db)
	ctx := t.Context()
	space, err := first.Space(ctx, f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	original := space.Revision
	err = first.Checkout(ctx, &space, "web", func(context.Context, store.CheckoutBinding) {
		query, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := f.service.List(query, "bob"); err != nil {
			t.Fatalf("another user's query blocked during checkout: %v", err)
		}
		current, err := other.Space(query, f.root.ID, child.ID)
		if err != nil || current.Revision == original {
			t.Fatalf("reservation not published: %+v, %v", current, err)
		}
		project, err := other.Project(query, "alice", f.root.ID)
		if err != nil {
			t.Fatal(err)
		}
		status(t, other.Checkout(query, &current, "web", func(context.Context, store.CheckoutBinding) { t.Fatal("duplicate checkout") }), 409)
		status(t, other.SaveSelection(query, &project, &current), 409)
		status(t, other.BeginRemoval(query, &project, []store.TaskSpace{current}, "plan", func(context.Context) error {
			t.Fatal("removal raced checkout")
			return nil
		}), 409)
	})
	if err != nil {
		t.Fatal(err)
	}
	current, err := other.Space(ctx, f.root.ID, child.ID)
	if err != nil || current.CheckoutUntil != 0 || current.Revision != space.Revision {
		t.Fatalf("reservation not released: %+v, %v", current, err)
	}
}

func TestExpiredCheckoutCannotPublishOverReplacement(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Feature"})
	first, other := store.New(f.db), store.New(f.db)
	ctx := t.Context()
	space, err := first.Space(ctx, f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = first.Checkout(ctx, &space, "web", func(ctx context.Context, binding store.CheckoutBinding) {
		if err := f.db.Model(&space).UpdateColumn("checkout_until", 1).Error; err != nil {
			t.Fatal(err)
		}
		current, err := other.Space(ctx, f.root.ID, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := other.Checkout(ctx, &current, "web", func(context.Context, store.CheckoutBinding) { current.Ready = false }); err != nil {
			t.Fatal(err)
		}
		status(t, binding.Publish(ctx), 409)
	})
	status(t, err, 409)
	current, err := other.Space(ctx, f.root.ID, child.ID)
	if err != nil || current.Ready || current.CheckoutUntil != 0 {
		t.Fatalf("late checkout replaced the new result: %+v, %v", current, err)
	}
}

func TestRetryUsesOriginalCheckoutSource(t *testing.T) {
	f := newFixture(t, "web")
	source := f.create(api.SpaceInput{Name: "Origin"})
	want := f.commit(source.ID, "web", "321")
	offline := projects.New(f.db, f.repositories, nil, nil)
	pending, err := offline.CreateSpace(t.Context(), "alice", f.root.ID, api.SpaceInput{
		Name: "Retry", RequestID: uuid.NewString(), SourceSpaceID: source.ID,
		Repos: []api.Pick{{RepositoryID: "web", BaseRef: "HEAD"}},
	})
	if err != nil || pending.Ready {
		t.Fatalf("offline creation %+v %v", pending, err)
	}
	got, err := f.service.Retry(t.Context(), "alice", f.root.ID, pending.ID, api.RetryInput{})
	if err != nil || !got.Ready || got.Repos[0].BaseSHA != want || got.TaskID == source.TaskID || got.SourceSpaceID != "" {
		t.Fatalf("retry should use %s as an independent task, got %+v %v", want, got, err)
	}
}

func TestRecoverPublishedSnapshotWithoutSource(t *testing.T) {
	recoverPublishedSnapshot(t, false)
}

func TestRecoverPublishedSnapshotAfterColdMove(t *testing.T) {
	recoverPublishedSnapshot(t, true)
}

func recoverPublishedSnapshot(t *testing.T, coldMove bool) {
	t.Helper()
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	task := f.create(api.SpaceInput{Name: "Task"})
	source := f.create(api.SpaceInput{Name: "Origin", Isolated: true, SourceSpaceID: task.ID})
	input := api.SpaceInput{Name: "Review", Isolated: true, SourceSpaceID: source.ID, RequestID: uuid.NewString()}
	createPending := func(in api.SpaceInput) api.Space {
		defer f.commands.Set(func(ctx context.Context, _ string, stdin io.Reader) ([]byte, error) {
			cmd := exec.CommandContext(ctx, "python3", "-s")
			cmd.Stdin = stdin
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+f.config, "GIT_CONFIG_NOSYSTEM=1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("snapshot %v %s", err, out)
			}
			return nil, io.ErrUnexpectedEOF
		})()
		got := f.create(in)
		if got.Ready {
			t.Fatal("expected lost receipt")
		}
		return got
	}
	first := createPending(input)
	input.Name, input.RequestID = "Next", uuid.NewString()
	second := createPending(input)
	// Both replays must verify the already published source HEAD, even if
	// new checkouts would now use a different default branch.
	f.repositories["web"].DefaultBranch = "release"
	if coldMove {
		coldRestoreProjectTo(t, f, filepath.Join(t.TempDir(), "workspace"))
		if err := f.service.Validate(t.Context(), "alice", f.root.ID, f.sb); err != nil {
			t.Fatal(err)
		}
	} else if _, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, source.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	got, err := f.service.Retry(t.Context(), "alice", f.root.ID, first.ID, api.RetryInput{})
	if err != nil || !got.Ready || got.ID != first.ID {
		t.Fatalf("retry %+v %v", got, err)
	}
	if got := f.create(input); !got.Ready || got.ID != second.ID {
		t.Fatalf("replay %+v", got)
	}
	if _, err := f.service.DeleteSpace(t.Context(), "alice", f.root.ID, first.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
}

func TestLostCheckoutAfterDeletingSource(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t, "web")
	f.service.SetWorkspaceSessions(new(sessionRemoval))
	source := f.create(api.SpaceInput{Name: "Origin"})
	client := rootCheckoutHook{Client: f.sb, lose: true}
	creator := projects.New(f.db, f.repositories, client.acquire, nil)
	t.Cleanup(creator.Stop)
	child, err := creator.CreateSpace(ctx, "alice", f.root.ID, api.SpaceInput{RequestID: uuid.NewString(), Name: "Independent", SourceSpaceID: source.ID})
	if err != nil || child.Ready || child.TaskID == source.TaskID || child.Repos[0].Error != "unavailable" {
		t.Fatalf("bad setup %+v %v", child, err)
	}
	local := filepath.Join(f.path(child.ID, "web"), "local.txt")
	write(t, local, "unfinished")
	if _, err = f.service.DeleteSpace(ctx, "alice", f.root.ID, source.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	got, err := f.service.Retry(ctx, "alice", f.root.ID, child.ID, api.RetryInput{})
	if err != nil || !got.Ready || got.Repos[0].BaseSHA == "" || read(t, local) != "unfinished" {
		t.Fatalf("failed to recover original checkout: %+v %v", got, err)
	}
	if _, err = f.service.DeleteSpace(ctx, "alice", f.root.ID, child.ID, api.DeleteInput{}); err == nil {
		t.Fatal("discarded local edits")
	}
	if err = os.Remove(local); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.DeleteSpace(ctx, "alice", f.root.ID, child.ID, api.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckoutReservationUsesDatabaseTime(t *testing.T) {
	f := newFixture(t, "web")
	child := f.create(api.SpaceInput{Name: "Review"})
	owner, peer := store.New(f.db), store.New(f.db)
	project, err := owner.Project(t.Context(), "alice", f.root.ID)
	if err != nil {
		t.Fatal(err)
	}
	current, err := owner.Space(t.Context(), f.root.ID, child.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = owner.Checkout(t.Context(), &current, "web", func(context.Context, store.CheckoutBinding) {
		fast := time.Now().Add(17 * time.Minute)
		synctest.Test(t, func(t *testing.T) {
			time.Sleep(fast.Sub(time.Now()))
			ctx := t.Context()
			fresh, err := peer.Space(ctx, f.root.ID, child.ID)
			if err != nil {
				t.Fatal(err)
			}
			status(t, peer.BeginRemoval(ctx, &project, []store.TaskSpace{fresh}, uuid.NewString(), func(context.Context) error { return nil }), 409)
			// A setup transition may publish independently, but must
			// preserve the checkout revision until its owner completes.
			if err := peer.UpdateSetup(ctx, project.ID, child.ID, func(space *store.TaskSpace, now time.Time) error {
				space.Repos[0].Setup = &api.Setup{State: api.SetupSucceeded, StartedAt: now}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	})
	if err != nil || current.CheckoutUntil != 0 || current.Repos[0].Setup == nil {
		t.Fatalf("lost checkout or setup after peer transition: %+v %v", current, err)
	}
}
