package remote

import (
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
)

const sshScheme = "ssh"

// IsSSHScope reports whether the validated scope uses an SSH remote.
func IsSSHScope(scope string) bool {
	return parseGitScope(scope).scheme == sshScheme
}

// ScopeForHost checks the original credential authority against a validated
// repository scope and returns exactly the scope written to the catalog.
func ScopeForHost(host, scope string) (string, error) {
	if strings.TrimSpace(host) == "" {
		return "", gitref.ErrGitCredentialHost
	}
	origin, err := gitref.NormalizeGitCredentialHost("", host)
	if err != nil {
		return "", err
	}
	authority := parseGitScope(origin)
	narrow := parseGitScope(scope)
	if scope == "" {
		return origin, nil
	}
	if narrow.host != authority.host || narrow.scheme != "" && narrow.scheme != authority.scheme {
		return "", gitref.ErrGitCredentialHost
	}
	if narrow.path == "" {
		return origin, nil
	}
	return origin + "/" + narrow.path, nil
}

type gitScope struct {
	scheme string
	host   string
	path   string
}

func parseGitScope(scope string) gitScope {
	if strings.Contains(scope, "://") {
		u, err := url.Parse(scope)
		if err != nil {
			return gitScope{}
		}
		return gitScope{scheme: u.Scheme, host: strings.ToLower(u.Host), path: gitScopeRepoPath(u.Path)}
	}
	if at, colon := strings.Index(scope, "@"), strings.Index(scope, ":"); at > 0 && colon > at {
		return gitScope{scheme: sshScheme, host: strings.ToLower(scope[at+1 : colon]), path: gitScopeRepoPath(scope[colon+1:])}
	}
	return gitScope{host: strings.ToLower(scope)}
}

func gitScopeRepoPath(path string) string {
	return strings.TrimSuffix(strings.Trim(strings.TrimSpace(path), "/"), ".git")
}
