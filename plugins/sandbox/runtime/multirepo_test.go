package runtime

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func TestSafeRepoName(t *testing.T) {
	for _, ok := range []string{"web", "api-svc", "a.b", "repo_1", " trimmed "} {
		if !safeRepoName(ok) {
			t.Errorf("%q should be safe", ok)
		}
	}
	for _, bad := range []string{"", "   ", ".", "..", "a/b", "../etc", `a\b`, "/abs"} {
		if safeRepoName(bad) {
			t.Errorf("%q should be unsafe", bad)
		}
	}
}

func TestRepoNameFromURL(t *testing.T) {
	cases := map[string]string{
		"https://git.host.cc/org/web.git": "web",
		"https://git.host.cc/org/web":     "web",
		"git@github.com:org/api.git":      "api",
		"ssh://git@host/org/infra.git/":   "infra",
		"":                                "",
	}
	for in, want := range cases {
		if got := reporef.RepoNameFromURL(in); got != want {
			t.Errorf("RepoNameFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}
