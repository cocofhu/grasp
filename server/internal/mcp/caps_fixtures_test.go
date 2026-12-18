package mcp

import "github.com/cocofhu/grasp/internal/models"

var (
	capsHistory = &models.AgentCapabilities{Tools: []string{"read_reference", "get_history"}}
	capsFiles   = &models.AgentCapabilities{Tools: []string{"send_file", "upload_file_artifact", "send_artifact"}}
	capsPlain   = &models.AgentCapabilities{}
	capsClarify = &models.AgentCapabilities{Tools: []string{"ask_question", "ask_form", "set_artifact_preview"}}
	capsPreview = &models.AgentCapabilities{Tools: []string{"set_preview"}}
)

type memoryArtifacts struct {
	data map[string]map[string]string
}

func (m *memoryArtifacts) Save(runID, nodeID, name, kind, content string) (string, error) {
	if m.data == nil {
		m.data = map[string]map[string]string{}
	}
	if m.data[runID] == nil {
		m.data[runID] = map[string]string{}
	}
	m.data[runID][name] = content
	return "id-" + name, nil
}
func (m *memoryArtifacts) Get(runID, name string) (string, bool) {
	c, ok := m.data[runID][name]
	return c, ok
}
func (m *memoryArtifacts) List(runID string) []ArtifactInfo { return nil }
func (m *memoryArtifacts) Delete(runID, name string) error {
	if m.data != nil && m.data[runID] != nil {
		delete(m.data[runID], name)
	}
	return nil
}
