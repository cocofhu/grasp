# Code hosting

## Capability

The platform module registers the `code-hosting` seam in `server/architecture.json`.
A provider normalizes a saved credential origin and binds that credential to its
repository.
The GitHub provider also reads issues, pull requests, and Discussions.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | `internal/codehosting/api` | Provider names, registry, credential and reference contracts |
| GitHub provider | `internal/codehosting/provider/github` | GitHub account and repository catalog entries, REST/GraphQL reference client |
| GitLab provider | `internal/codehosting/provider/gitlab` | GitLab repository catalog entries |
| Credential and runtime consumers | `internal/credential`, `internal/runtime` | Validate the stored origin, select the existing token key, and apply the repository scope before handing credentials to the sandbox |
| Reference consumer | `internal/conversationops/references/github.go` | Share one GitHub client across Issue, PR, and Discussion lookups. Pass reference credentials lazily within the current repository scope |

`internal/codehosting/module.go` registers `github` and `gitlab` in
`newRegistry`. The existing credential provider aliases select the origin
default and token key. Repository credentials select the host provider through
the same key when building the sandbox catalog. Explicit origins retain the
existing scheme, host, port and repository restrictions.

Capability methods take `context.Context` first. GitHub's lazy token resolver
is a caller-supplied dependency alongside the search DTO. The client shares
its existing cache and rate-limit state within one Conversation service instance.
The public reference parser still accepts only the existing GitHub targets.
General repository scopes keep the existing SSH handling.

## Contract tests

`codehostingtest.RunContractTests` exercises origin defaults and validation,
repository matching and rejection, and exact catalog scope and secret. Both providers run it. The production
registry test `TestRegisteredProvidersRunContract` runs it for every registered
name. Each provider also verifies its original catalog kind.
The existing GitHub client tests exercise REST/GraphQL requests, lazy token
selection, credential-specific caching, quota and errors.

## Add a provider

1. Add an implementation in its own provider directory. Keep origin matching
   and discovery rules inside the existing credential boundary.
2. Register its name, token key and compatible aliases in `codehosting/module.go`.
   Add the package to the platform paths in `server/modules/platform.json` and to the seam in `server/architecture.json`.
3. Run the shared contract and extend the production registry coverage.
4. Verify the original catalog contracts and run archguard.
