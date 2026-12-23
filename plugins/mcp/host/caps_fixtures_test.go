package mcp

import grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"

var (
	capsHistory = &grantsapi.AgentCapabilities{Tools: []string{"read_reference", "get_history"}}
	capsFiles   = &grantsapi.AgentCapabilities{Tools: []string{"send_file", "upload_file_artifact", "send_artifact"}}
	capsPlain   = &grantsapi.AgentCapabilities{}
	capsClarify = &grantsapi.AgentCapabilities{Tools: []string{"ask_question", "ask_form", "set_artifact_preview"}}
	capsPreview = &grantsapi.AgentCapabilities{Tools: []string{"set_preview"}}
)

type memoryArtifacts struct {
	data map[string]map[string]string
}

func (m *memoryArtifacts) Save(sessionID, name, kind, content string) (string, error) {
	if m.data == nil {
		m.data = map[string]map[string]string{}
	}
	if m.data[sessionID] == nil {
		m.data[sessionID] = map[string]string{}
	}
	m.data[sessionID][name] = content
	return "id-" + name, nil
}
func (m *memoryArtifacts) Get(sessionID, name string) (string, bool) {
	c, ok := m.data[sessionID][name]
	return c, ok
}
func (m *memoryArtifacts) List(sessionID string) []ArtifactInfo { return nil }
func (m *memoryArtifacts) Delete(sessionID, name string) error {
	if m.data != nil && m.data[sessionID] != nil {
		delete(m.data[sessionID], name)
	}
	return nil
}
