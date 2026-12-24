package gateway

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

// RepoSpec is one repository cloned into the sandbox at <workspace>/<Name>/.
// AuthorName / AuthorEmail become the clone's local user.name / user.email;
// empty fields keep the sandbox-wide default.
type RepoSpec struct {
	Name        string
	URL         string
	Branch      string
	AuthorName  string
	AuthorEmail string
}

// EnvRepoAuthors carries per-repository commit authors to startup.sh as a JSON
// array of {"name","userName","userEmail"} keyed by clone directory.
const EnvRepoAuthors = envauth.EnvRepoAuthors

type repoAuthor struct {
	Name      string `json:"name"`
	UserName  string `json:"userName,omitempty"`
	UserEmail string `json:"userEmail,omitempty"`
}

// EncodeRepoAuthors serializes the authors of repos that set one. Empty when
// none does, so the variable can be left out.
func EncodeRepoAuthors(repos []RepoSpec) string {
	var out []repoAuthor
	for _, r := range repos {
		name, user, email := strings.TrimSpace(r.Name), strings.TrimSpace(r.AuthorName), strings.TrimSpace(r.AuthorEmail)
		if name == "" || user == "" && email == "" {
			continue
		}
		out = append(out, repoAuthor{Name: name, UserName: user, UserEmail: email})
	}
	if len(out) == 0 {
		return ""
	}
	body, _ := json.Marshal(out)
	return string(body)
}

// ApplyRepoEnv sets the clone list and commit authors for repos, replacing
// whatever an Agent or platform env put there.
func ApplyRepoEnv(env map[string]string, repos []RepoSpec) {
	env["GIT_REPOS"] = EncodeRepos(repos)
	if authors := EncodeRepoAuthors(repos); authors != "" {
		env[EnvRepoAuthors] = authors
	} else {
		delete(env, EnvRepoAuthors)
	}
}

// EncodeRepos serializes repos into the GIT_REPOS env var consumed by the
// sandbox startup script: comma-separated "name|url|branch" entries.
func EncodeRepos(repos []RepoSpec) string {
	parts := make([]string, 0, len(repos))
	for _, r := range repos {
		name := strings.TrimSpace(r.Name)
		url := strings.TrimSpace(r.URL)
		if name == "" || url == "" {
			continue
		}
		entry := name + "|" + url
		if b := strings.TrimSpace(r.Branch); b != "" {
			entry += "|" + b
		}
		parts = append(parts, entry)
	}
	return strings.Join(parts, ",")
}
