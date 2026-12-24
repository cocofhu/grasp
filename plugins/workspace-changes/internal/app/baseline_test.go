package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func localWorkspace(root string) *WorkspaceGit {
	execute := func(ctx context.Context, _ string, _ int, command string, stdin io.Reader) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Stdin = stdin
		return cmd.CombinedOutput()
	}
	return &WorkspaceGit{Guest: &gateway.Sandbox{Executor: execute, WorkspaceDir: root}}
}

func localWorkspaceGit(t *testing.T) func(string, ...string) string {
	t.Helper()
	for _, tool := range []string{"git", "python3", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required by the sandbox", tool)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	return func(dir string, args ...string) string {
		t.Helper()
		options := []string{"-C", dir, "-c", "user.name=Baseline fixture", "-c", "user.email=fixture@example.invalid"}
		cmd := exec.CommandContext(t.Context(), "git", append(options, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
}

func TestSpaceBaselineSurvivesIndependentClone(t *testing.T) {
	ctx := t.Context()
	git := localWorkspaceGit(t)
	write := func(dir, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const repoName = "仓库 [test]"
	remote, seed, first, second := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	git(remote, "init", "--bare", "-b", "main")
	git(seed, "init", "-b", "main")
	write(seed, "original run checkout\n")
	git(seed, "add", "README.md")
	git(seed, "commit", "-m", "baseline")
	firstHead := git(seed, "rev-parse", "HEAD")
	git(seed, "push", remote, "HEAD:refs/heads/main")
	git(first, "clone", "--no-local", remote, repoName)

	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "review.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	scope := changesapi.Scope{SpaceID: "run-baseline", Workspace: "workspace",
		Repos: []changesapi.Repo{{RepoDirName: repoName}}}
	service := New(db, 0, testOwners(db))
	service.Initialize(ctx, localWorkspace(first), scope)
	var baseline store.WorkspaceChangeBaseline
	if err := service.scoped(db, scope).Take(&baseline).Error; err != nil {
		t.Fatal(err)
	}
	tree := baseline.Trees[repoName]
	if tree.Head != firstHead || tree.Ref == firstHead || tree.Pack == "" || baseline.ArchiveID == "" {
		t.Fatalf("initial tree not archived: %+v", tree)
	}

	git(seed, "checkout", "--orphan", "replacement")
	write(seed, "unrelated remote checkout\n")
	git(seed, "add", "README.md")
	git(seed, "commit", "-m", "replacement")
	git(seed, "push", "--force", remote, "HEAD:refs/heads/main")
	git(second, "clone", "--no-local", remote, repoName)
	for _, folder := range []string{remote, first, seed} {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
	check := exec.CommandContext(ctx, "git", "-C", filepath.Join(second, repoName), "cat-file", "-e", tree.Ref)
	if err := check.Run(); err == nil {
		t.Fatal("new clone unexpectedly contains the original tree")
	}
	scope.SessionID = "second-chat"
	sb := localWorkspace(second)
	service.Initialize(ctx, sb, scope)

	repo := filepath.Join(second, repoName)
	indexPath := filepath.Join(repo, ".git", "index")
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	write(repo, "new work from the second sandbox\n")
	archived, err := service.record(ctx, sb, scope)
	if err != nil || archived == nil {
		t.Fatalf("cumulative archive: %+v (%v)", archived, err)
	}
	if repo := archived.Repos[0]; repo.BaseSHA != firstHead || repo.From != tree.Ref || repo.FileCount != 1 {
		t.Fatalf("comparison used the wrong tree: %+v", repo)
	}
	snap := snapshotView(archived)
	file, err := service.File(ctx, scope.SpaceID, snap.ID, snap.Repos[0].Files[0].ID)
	if err != nil || file.Before == nil || file.After == nil || *file.Before != "original run checkout\n" || *file.After != "new work from the second sandbox\n" {
		t.Fatalf("incorrect archive %+v (%v)", file, err)
	}
	if indexAfter, err := os.ReadFile(indexPath); err != nil || !bytes.Equal(indexBefore, indexAfter) {
		t.Fatalf("restoring the baseline changed the real index: %v", err)
	}
}

func TestRetryExtendsBaselineBeforeComparingLateTurn(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	git := localWorkspaceGit(t)
	setup := func(name string) changesapi.Repo {
		dir := filepath.Join(root, name)
		git(root, "init", "-b", "main", name)
		if err := os.WriteFile(filepath.Join(dir, "file"), []byte("start"), 0600); err != nil {
			t.Fatal(err)
		}
		git(dir, "add", "file")
		git(dir, "commit", "-m", "start")
		return changesapi.Repo{RepoDirName: name, BaseSHA: git(dir, "rev-parse", "HEAD")}
	}
	db := databasetest.TemporarySQLite(t)
	members := []changesapi.Repo{setup("web")}
	scope := changesapi.Scope{SpaceID: "space", Workspace: "space", Repos: members}
	owners := testOwners(db)
	owners.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) { return members, nil }
	service := New(db, 0, owners)
	sb := localWorkspace(root)
	service.Initialize(ctx, sb, scope)
	members = append(members, setup("api"))
	start := members[1].BaseSHA
	members[1].BaseSHA = ""
	if err := service.Refresh(ctx, sb, scope); err != nil {
		t.Fatal(err)
	}
	pending, err := selectLatest(service.comparisons(db, scope, scope.Workspace))
	if err != nil || len(pending.Repos) != 2 || !pending.Repos[1].Unavailable || pending.Repos[1].From != "" {
		t.Fatalf("used HEAD without a checkout receipt: %+v %v", pending, err)
	}
	members[1].BaseSHA = start
	for _, repo := range members {
		if err := os.WriteFile(filepath.Join(root, repo.RepoDirName, "file"), []byte("modified"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Refresh(ctx, sb, scope); err != nil {
		t.Fatal(err)
	}
	service.Finish(ctx, sb, scope)
	snap, err := selectLatest(service.comparisons(db, scope, scope.Workspace))
	if err != nil || len(snap.Repos) != 2 {
		t.Fatalf("lost member: %+v %v", snap, err)
	}
	for i, repo := range snap.Repos {
		if repo.BaseSHA != members[i].BaseSHA || repo.FileCount != 1 {
			t.Fatalf("wrong base: %+v", repo)
		}
	}
	var row store.WorkspaceChangeBaseline
	if err := service.scoped(db, scope).Take(&row).Error; err != nil || row.Trees["api"].ArchiveID == "" || row.Trees["web"].Pack == "" {
		t.Fatalf("lost archive: %+v %v", row, err)
	}
}

func TestPrunedLateCheckoutDoesNotBlockOtherRepositories(t *testing.T) {
	ctx := t.Context()
	git := localWorkspaceGit(t)
	root := t.TempDir()
	setup := func(name string) changesapi.Repo {
		dir := filepath.Join(root, name)
		git(root, "init", "-b", "main", name)
		git(dir, "commit", "--allow-empty", "-m", "initial")
		return changesapi.Repo{RepoDirName: name, BaseSHA: git(dir, "rev-parse", "HEAD")}
	}
	write := func(repo, name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, repo, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	db := databasetest.TemporarySQLite(t)
	members := []changesapi.Repo{setup("web")}
	scope := changesapi.Scope{SpaceID: "space", Workspace: "space", Repos: members}
	owners := testOwners(db)
	owners.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) { return members, nil }
	service := New(db, 0, owners)
	sb := localWorkspace(root)
	service.Initialize(ctx, sb, scope)

	late := setup("api")
	dir := filepath.Join(root, "api")
	git(dir, "switch", "-c", "temporary")
	write("api", "temporary.txt", "checkout only")
	git(dir, "add", "temporary.txt")
	git(dir, "commit", "-m", "temporary base")
	late.BaseSHA = git(dir, "rev-parse", "HEAD")
	tree := git(dir, "rev-parse", "HEAD^{tree}")
	bundle := filepath.Join(t.TempDir(), "original.bundle")
	git(dir, "bundle", "create", bundle, "temporary")
	git(dir, "switch", "-c", "topic")
	members = append(members, late)
	write("api", "topic.txt", "after checkout")
	git(dir, "add", "topic.txt")
	git(dir, "commit", "-m", "topic")
	git(dir, "rebase", "--onto", "main", "temporary")
	git(dir, "branch", "-D", "temporary")
	git(dir, "reflog", "expire", "--expire=now", "--all")
	git(dir, "gc", "--prune=now")
	git(dir, "fsck")
	objects := git(dir, "cat-file", "--batch-check=%(objectname)", "--batch-all-objects")
	if strings.Contains(objects, late.BaseSHA) || strings.Contains(objects, tree) {
		t.Fatal("expected the original commit and tree to be pruned")
	}

	check := func(value string) {
		t.Helper()
		view, err := service.List(ctx, scope, scope.Workspace)
		if err != nil || view.Snapshot == nil || len(view.Snapshot.Repos) != len(members) {
			t.Fatalf("missing comparison: %+v %v", view, err)
		}
		web, unavailable := view.Snapshot.Repos[0], view.Snapshot.Repos[1]
		if web.Unavailable || web.BaseSHA != members[0].BaseSHA || len(web.Files) != 1 || web.Files[0].Path != "edited.txt" {
			t.Fatalf("lost web changes: %+v", web)
		}
		file, err := service.File(ctx, scope.SpaceID, view.Snapshot.ID, web.Files[0].ID)
		if err != nil || file.After == nil || *file.After != value {
			t.Fatalf("stale web contents: %+v %v", file, err)
		}
		if unavailable.Directory != "api" || !unavailable.Unavailable || unavailable.From != "" {
			t.Fatalf("replaced checkout with a different baseline: %+v", unavailable)
		}
		if len(members) == 3 {
			if docs := view.Snapshot.Repos[2]; docs.Unavailable || docs.BaseSHA != members[2].BaseSHA || len(docs.Files) != 1 || docs.Files[0].Path != "docs.txt" {
				t.Fatalf("lost late member after unavailable repository: %+v", docs)
			}
		}
	}
	write("web", "edited.txt", "refresh")
	if err := service.Refresh(ctx, sb, scope); err != nil {
		t.Fatal(err)
	}
	check("refresh")

	// Another late member can still acquire and archive its baseline.
	members = append(members, setup("docs"))
	write("docs", "docs.txt", "new work")
	write("web", "edited.txt", "finish")
	service.Finish(ctx, sb, scope)
	check("finish")
	var row store.WorkspaceChangeBaseline
	if err := service.scoped(db, scope).Take(&row).Error; err != nil || len(row.Trees) != 2 || row.Trees["web"].Pack == "" || row.Trees["docs"].Pack == "" {
		t.Fatalf("incorrect partial baseline: %+v %v", row, err)
	}

	git(dir, "fetch", bundle, "temporary")
	if err := service.Refresh(ctx, sb, scope); err != nil {
		t.Fatal(err)
	}
	snap, err := selectLatest(service.comparisons(db, scope, scope.Workspace))
	if err != nil || len(snap.Repos) != 3 {
		t.Fatalf("missing recovery snapshot: %+v %v", snap, err)
	}
	if got := snap.Repos[1]; got.Unavailable || got.BaseSHA != late.BaseSHA || got.From != tree || got.FileCount != 2 {
		t.Fatalf("failed to retry original checkout: %+v", got)
	}
}

func TestStaleComparisonCannotReplaceExpandedBaseline(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	owners := testOwners(db)
	svc := New(db, 0, owners)
	scope := changesapi.Scope{SpaceID: "space", Workspace: "space", Repos: []changesapi.Repo{{RepoDirName: "web"}}}
	baseline := store.WorkspaceChangeBaseline{SpaceID: scope.SpaceID, Trees: changesapi.Trees{"web": {Ref: "original", Pack: "one"}, "api": {Ref: "retry"}}}
	if err := db.Create(&baseline).Error; err != nil {
		t.Fatal(err)
	}
	stale := baseline
	stale.Trees = changesapi.Trees{"web": {Ref: "original", Pack: "one"}}
	if err := svc.saveBaseline(ctx, scope, &stale); !errors.Is(err, changesapi.ErrUnavailable) {
		t.Fatalf("stale baseline: %v", err)
	}
	fixture := &reviewGitFixture{after: worktree.Snapshot{Ref: "current"}}
	if err := svc.Refresh(ctx, fixture, scope); !errors.Is(err, changesapi.ErrUnavailable) {
		t.Fatalf("stale member list: %v", err)
	}
	svc.owners.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) { return nil, changesapi.ErrUnavailable }
	if err := svc.Refresh(ctx, fixture, scope); !errors.Is(err, changesapi.ErrUnavailable) {
		t.Fatalf("lookup failure: %v", err)
	}
	svc.Initialize(ctx, fixture, scope)
	svc.owners.Members = func(*gorm.DB, string) ([]changesapi.Repo, error) {
		return []changesapi.Repo{{RepoDirName: "web"}, {RepoDirName: "api"}}, nil
	}
	if _, err := svc.compare(ctx, fixture, scope, stale.Trees, changesapi.Trees{"web": {Ref: "changed"}}, 1); !errors.Is(err, changesapi.ErrUnavailable) {
		t.Fatalf("stale comparison: %v", err)
	}
	if err := db.Delete(&baseline).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.saveBaseline(ctx, scope, &stale); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("recreated deleted baseline: %v", err)
	}
}

type interruptedExport struct {
	*WorkspaceGit
	exports map[string]int
}

func (g *interruptedExport) ExportWorkspaceTree(ctx context.Context, query worktree.Query) (io.ReadCloser, error) {
	g.exports[query.Directory]++
	if query.Directory == "web" && g.exports["web"] == 1 {
		return nil, io.ErrUnexpectedEOF
	}
	return g.WorkspaceGit.ExportWorkspaceTree(ctx, query)
}

func TestRetryMissingBaselinePack(t *testing.T) {
	for _, operation := range []string{"initialize", "refresh", "finish"} {
		t.Run(operation, func(t *testing.T) {
			ctx, git := t.Context(), localWorkspaceGit(t)
			root := t.TempDir()
			scope := changesapi.Scope{SpaceID: "space", Workspace: "workspace"}
			for _, name := range []string{"web", "api"} {
				dir := filepath.Join(root, name)
				git(root, "init", "-b", "main", name)
				git(dir, "commit", "--allow-empty", "-m", "initial")
				scope.Repos = append(scope.Repos, changesapi.Repo{RepoDirName: name})
			}
			db := databasetest.TemporarySQLite(t)
			s := New(db, 0, testOwners(db))
			sb := &interruptedExport{localWorkspace(root), make(map[string]int)}
			draft := filepath.Join(root, "web", "draft")
			if err := os.WriteFile(draft, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			s.Initialize(ctx, sb, scope)
			var before, after store.WorkspaceChangeBaseline
			if err := s.scoped(db, scope).Take(&before).Error; err != nil || before.Trees["api"].Pack == "" || before.Trees["web"].Pack != "" {
				t.Fatalf("expected partial archive: %+v %v", before, err)
			}
			if err := os.WriteFile(draft, []byte("edited"), 0600); err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "initialize":
				s.Initialize(ctx, sb, scope)
			case "refresh":
				if err := s.Refresh(ctx, sb, scope); err != nil {
					t.Fatal(err)
				}
			case "finish":
				s.Finish(ctx, sb, scope)
			}
			if err := s.scoped(db, scope).Take(&after).Error; err != nil {
				t.Fatal(err)
			}
			web := after.Trees["web"]
			if web.Pack == "" || web.ArchiveID == "" || web.Ref != before.Trees["web"].Ref ||
				after.Trees["api"] != before.Trees["api"] || sb.exports["web"] != 2 || sb.exports["api"] != 1 {
				t.Fatalf("retry replaced or missed the baseline: %+v exports=%v", after, sb.exports)
			}
		})
	}
}

func TestInitialMemberWithFailedPinCannotUseCheckoutAsBaseline(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	git := localWorkspaceGit(t)
	scope := changesapi.Scope{SpaceID: "review", Workspace: "workspace"}
	for _, dir := range []string{"web", "api"} {
		git(root, "init", "-b", "main", dir)
		path := filepath.Join(root, dir)
		git(path, "commit", "--allow-empty", "-m", "start")
		scope.Repos = append(scope.Repos, changesapi.Repo{RepoDirName: dir, BaseSHA: git(path, "rev-parse", "HEAD")})
	}
	if err := os.WriteFile(filepath.Join(root, "api", "prior.txt"), []byte("imported draft"), 0600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(root, "api", ".git", baselinePin(scope, "api")+".lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	db := databasetest.TemporarySQLite(t)
	sb := localWorkspace(root)
	New(db, 0, testOwners(db)).Initialize(ctx, sb, scope)
	peer := New(db, 0, testOwners(db))
	check := func(edits int) {
		t.Helper()
		view, err := peer.List(ctx, scope, "")
		if err != nil || view.Snapshot == nil || len(view.Snapshot.Repos) != 2 {
			t.Fatalf("missing comparison: %+v %v", view, err)
		}
		web, api := view.Snapshot.Repos[0], view.Snapshot.Repos[1]
		if !api.Unavailable || api.FileCount != 0 || api.BaseSHA != "" || web.Unavailable || web.FileCount != edits {
			t.Fatalf("partial capture changed the baseline: %+v", view.Snapshot.Repos)
		}
	}
	check(0)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	peer.Initialize(ctx, sb, scope)
	if err := peer.Refresh(ctx, sb, scope); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := os.WriteFile(filepath.Join(root, "web", "new.txt"), []byte("after launch"), 0600); err != nil {
		t.Fatal(err)
	}
	peer.Finish(ctx, sb, scope)
	check(1)
}
