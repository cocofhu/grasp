package tool

func StringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}
