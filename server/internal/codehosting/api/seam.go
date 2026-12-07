package api

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
)

// Name identifies a code host in the compile-time registry.
//
//grasp:enum
type Name string

const (
	Unset  Name = ""
	GitHub Name = "github"
	GitLab Name = "gitlab"
)

// RepositoryCredential describes the selected credential and the repository it
// may authorize. Scope has already passed Git repository URL validation.
type RepositoryCredential struct {
	Repository string
	Origin     string
	Scope      string
	Secret     string
	Login      string
}

type Provider interface {
	CredentialOrigin(ctx context.Context, raw string) (string, error)
	MatchRepository(ctx context.Context, input RepositoryCredential) (GitCredential, error)
	DeliveryInstructions(ctx context.Context, language lang.Tag) string
}

type Providers interface {
	Lookup(name Name) (Provider, bool)
	ForAlias(alias string) (Provider, bool)
	CredentialEnv(alias string) string
	ForCredentialEnv(key string) (Provider, bool)
	Names() []Name
}

type registration struct {
	name     Name
	provider Provider
	envKey   string
	aliases  []string
}

type Registry struct {
	registered []registration
}

func (r *Registry) Register(name Name, provider Provider, envKey string, aliases ...string) {
	if _, exists := r.Lookup(name); exists || name == Unset || provider == nil || envKey == "" {
		panic("invalid code hosting registration: " + string(name))
	}
	r.registered = append(r.registered, registration{name, provider, envKey, aliases})
}

func (r *Registry) Lookup(name Name) (Provider, bool) {
	for _, entry := range r.registered {
		if entry.name == name {
			return entry.provider, true
		}
	}
	return nil, false
}

func (r *Registry) ForAlias(alias string) (Provider, bool) {
	entry := r.forAlias(alias)
	return entry.provider, entry.provider != nil
}

func (r *Registry) CredentialEnv(alias string) string {
	return r.forAlias(alias).envKey
}

func (r *Registry) forAlias(alias string) registration {
	alias = strings.ToLower(strings.TrimSpace(alias))
	for _, entry := range r.registered {
		if string(entry.name) == alias {
			return entry
		}
		for _, alternate := range entry.aliases {
			if alias == alternate {
				return entry
			}
		}
	}
	return registration{}
}

func (r *Registry) ForCredentialEnv(key string) (Provider, bool) {
	key = strings.TrimSpace(key)
	for _, entry := range r.registered {
		if entry.envKey == key {
			return entry.provider, true
		}
	}
	return nil, false
}

func (r *Registry) Names() []Name {
	out := make([]Name, 0, len(r.registered))
	for _, entry := range r.registered {
		out = append(out, entry.name)
	}
	return out
}
