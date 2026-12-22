package conversationwire

// WorkspaceProperties is shared by explicit creation and the optional
// checkout embedded in a handoff.
func WorkspaceObject(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": required}
}
func WorkspaceProperties() map[string]any {
	str := map[string]any{"type": "string"}
	repo := WorkspaceObject(map[string]any{
		"repositoryId": str, "baseRef": str, "branch": str, "required": map[string]any{"type": "boolean", "default": true},
	}, "repositoryId")
	return map[string]any{
		"requestId": str, "name": str, "branch": str, "repos": map[string]any{"type": "array", "items": repo},
	}
}
