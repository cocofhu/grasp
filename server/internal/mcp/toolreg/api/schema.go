package api

func StringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func StringList(description string) map[string]any {
	return map[string]any{"type": "array", "description": description, "items": map[string]any{"type": "string"}}
}

func ObjectList(description string, props map[string]any, required ...string) map[string]any {
	item := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		item["required"] = required
	}
	return map[string]any{"type": "array", "description": description, "items": item}
}
