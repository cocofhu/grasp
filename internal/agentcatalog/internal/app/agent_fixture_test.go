package app

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest/zipfixture"
)

func NewAgentService(root string) *AgentService {
	return New(root, Options{ValidateCapabilities: agentcapabilities.Validate})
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
