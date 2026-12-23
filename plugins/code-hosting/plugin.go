// Package codehosting provides the repository hosts and GitHub reference client.
package codehosting

import (
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	hosts "github.com/cocofhu/grasp/plugins/code-hosting/hosts"
)

type Inputs struct{}

type Outputs struct {
	GitHubClient api.GitHubReferences `cap:"code-hosting.github"`
}

// Register shares one reference client per installation. Callers supply the
// repository scope and credential for each operation.
func Register(_ registry.Env, _ Inputs) (Outputs, error) {
	return Outputs{GitHubClient: hosts.NewPublicGitHubReferences()}, nil
}
