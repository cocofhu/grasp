package gateway

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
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

// DecodeRepoAuthors parses EnvRepoAuthors; malformed values yield nil.
func DecodeRepoAuthors(s string) map[string][2]string {
	var in []repoAuthor
	if json.Unmarshal([]byte(strings.TrimSpace(s)), &in) != nil {
		return nil
	}
	out := make(map[string][2]string, len(in))
	for _, a := range in {
		out[a.Name] = [2]string{a.UserName, a.UserEmail}
	}
	return out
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

// DecodeRepos parses the GIT_REPOS wire format (comma-separated
// "name|url|branch" entries) produced by EncodeRepos. Entries missing a URL,
// with an unsafe name, or with fewer than two '|' fields are skipped. A blank
// name is derived from the URL when possible.
func DecodeRepos(s string) []RepoSpec {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]RepoSpec, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.SplitN(part, "|", 3)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimSpace(fields[0])
		url := strings.TrimSpace(fields[1])
		branch := ""
		if len(fields) >= 3 {
			branch = strings.TrimSpace(fields[2])
		}
		if name == "" {
			name = reporef.RepoNameFromURL(url)
		}
		if name == "" || url == "" || seen[name] {
			continue
		}
		// Same escape guard as runtime.safeRepoName / startup.sh.
		if name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
			continue
		}
		seen[name] = true
		out = append(out, RepoSpec{Name: name, URL: url, Branch: branch})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
