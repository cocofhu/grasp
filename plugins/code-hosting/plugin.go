// Package codehosting provides repository host metadata.
package codehosting

import (
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/code-hosting/api"
)

type Inputs struct{}

type Outputs struct {
	GitHub api.GitHubEndpoint
}

func Register(_ registry.Env, _ Inputs) (Outputs, error) {
	return Outputs{GitHub: api.GitHubEndpoint{BaseURL: api.PublicGitHubAPI}}, nil
}
