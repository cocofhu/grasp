package gateway

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func TestRepoNameFromURL(t *testing.T) {
	cases := map[string]string{
		"https://git.host.cc/org/web.git":  "web",
		"https://git.host.cc/org/web":      "web",
		"git@github.com:org/api.git":       "api",
		"ssh://git@host/org/infra.git/":    "infra",
		"https://git.host.cc/org/web.git/": "web",
		"":                                 "",
		"   ":                              "",
	}
	for in, want := range cases {
		if got := reporef.RepoNameFromURL(in); got != want {
			t.Errorf("RepoNameFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEncodeRepos(t *testing.T) {
	// name|url with an optional |branch, comma-separated.
	got := EncodeRepos([]RepoSpec{
		{Name: "web", URL: "https://h/w.git", Branch: "dev"},
		{Name: "api", URL: "https://h/a.git"},
	})
	want := "web|https://h/w.git|dev,api|https://h/a.git"
	if got != want {
		t.Errorf("EncodeRepos = %q, want %q", got, want)
	}

	// Entries missing a name or URL are skipped; surrounding whitespace trimmed.
	got2 := EncodeRepos([]RepoSpec{
		{Name: " web ", URL: " https://h/w.git "},
		{Name: "", URL: "https://h/x.git"},
		{Name: "api", URL: ""},
	})
	if got2 != "web|https://h/w.git" {
		t.Errorf("EncodeRepos (skip/trim) = %q", got2)
	}

	if got3 := EncodeRepos(nil); got3 != "" {
		t.Errorf("nil repos should encode to empty, got %q", got3)
	}
}

// Exercise the consumer shipped to the sandbox with real local repositories.
func TestStartupConsumesRepositoryEnvironment(t *testing.T) {
	script, err := os.ReadFile("../../../sandbox-gateway/sandbox/scripts/startup.sh")
	if err != nil {
		t.Fatal(err)
	}
	var functions strings.Builder
	for _, name := range []string{"repo_name_from_url", "prepare_repo_checkout", "apply_repo_author", "configure_repositories"} {
		_, body, ok := strings.Cut(string(script), "\n"+name+"() {")
		if !ok {
			t.Fatalf("missing %s", name)
		}
		body, _, ok = strings.Cut(body, "\n}")
		if !ok {
			t.Fatalf("incomplete %s", name)
		}
		functions.WriteString(name + "() {" + body + "\n}\n")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "demo.git")
	env := map[string]string{}
	ApplyRepoEnv(env, []RepoSpec{
		{Name: "web", URL: repo, Branch: "dev", AuthorName: " Bot ", AuthorEmail: "bot@example.com"},
		{Name: "api", URL: repo},
	})
	cmd := exec.CommandContext(t.Context(), "bash", "-eu", "-c", functions.String()+`
SOURCE_DIR="$HOME/source"
git init -q -b main "$REPO"
git -C "$REPO" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m init
git -C "$REPO" branch dev
configure_repositories "$HOME/manifest"
test ! -e "$WORKSPACE_DIR/web"
test "$(git -C "$SOURCE_DIR/web" branch --show-current)" = dev
test "$(git -C "$SOURCE_DIR/api" branch --show-current)" = main
test "$(git -C "$SOURCE_DIR/web" config --local user.name)" = Bot
test "$(git -C "$SOURCE_DIR/web" config --local user.email)" = bot@example.com
! git -C "$SOURCE_DIR/api" config --local user.name
GIT_REPOS="|$REPO|main,invalid"
configure_repositories "$HOME/manifest"
test "$(git -C "$SOURCE_DIR/demo" branch --show-current)" = main
GIT_REPOS=""
configure_repositories "$HOME/manifest"
`)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "REPO=" + repo, "WORKSPACE_DIR=" + filepath.Join(root, "work"), "GIT_REPOS=" + env["GIT_REPOS"], EnvRepoAuthors + "=" + env[EnvRepoAuthors]}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("startup: %v\n%s", err, out)
	}
}
