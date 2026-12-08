package app

import (
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest/zipfixture"
	"github.com/cocofhu/grasp/internal/nodereg"
)

func NewAgentService(root string) *AgentService {
	return New(root, Options{ValidateCapabilities: nodereg.ValidateCapabilities})
}

var buildTestZip = zipfixture.BuildZIP

func agentHasFilePath(a Agent, path string) bool {
	for _, f := range a.Files {
		if f.Path == path {
			return true
		}
	}
	return false
}

func filePaths(a Agent) []string {
	out := make([]string, 0, len(a.Files))
	for _, f := range a.Files {
		out = append(out, f.Path)
	}
	return out
}
