package main

import (
	"fmt"
	"slices"
	"strings"
)

func at(root object, path ...string) object {
	for _, k := range path {
		root, _ = root[k].(object)
	}
	return root
}

// Narrow the shared input and search schemas together with their routes.
func (p *product) projectReferences(doc object) error {
	components := at(doc, "components")
	schemas := at(components, "schemas")
	submit := at(schemas, "ConversationSubmitInput", "properties")
	if at(submit, "references") == nil {
		return fmt.Errorf("missing reference input schema")
	}
	if !slices.Contains(p.Plugins, "reference") {
		delete(submit, "references")
		delete(at(components, "parameters"), "ReferenceLaneQuery")
		delete(at(components, "responses"), "ReferenceSearchResult")
		for _, key := range []string{"ConversationSubmitReference", "ReferenceSearchResult", "ReferenceSearchLane", "BuiltinReferenceSearchLane", "ReferenceExtensionId", "ConversationReferenceCandidate", "GitHubReferenceCandidate", "ArtifactReferenceCandidate", "ExtensionReferenceCandidate"} {
			delete(schemas, key)
		}
		return nil
	}
	parts := p.Parts["reference"]
	var lanes, kinds []any
	var candidates []object
	builtin := make(map[string]bool)
	for _, source := range []struct {
		part, schema string
		lanes        []any
	}{
		{"conversation", "ConversationReferenceCandidate", []any{"conversation"}},
		{"github", "GitHubReferenceCandidate", []any{"github", "discussion"}},
		{"artifact", "ArtifactReferenceCandidate", []any{"artifact"}},
	} {
		builtin[source.part] = true
		if !slices.Contains(parts, source.part) {
			delete(schemas, source.schema)
			continue
		}
		values, _ := at(schemas, source.schema, "properties", "kind")["enum"].([]any)
		if len(values) == 0 {
			return fmt.Errorf("missing reference kinds for %s", source.part)
		}
		lanes = append(lanes, source.lanes...)
		kinds = append(kinds, values...)
		candidates = append(candidates, refSchema(source.schema))
	}
	var extensions []string
	for _, part := range parts {
		if !builtin[part] {
			extensions = append(extensions, "x_"+strings.ReplaceAll(part, "-", "_"))
		}
	}
	var laneOptions, kindOptions []object
	if len(lanes) > 0 {
		schemas["BuiltinReferenceSearchLane"] = object{"type": "string", "enum": lanes}
		laneOptions = append(laneOptions, refSchema("BuiltinReferenceSearchLane"))
		kindOptions = append(kindOptions, object{"type": "string", "enum": kinds})
	} else {
		delete(schemas, "BuiltinReferenceSearchLane")
	}
	if len(extensions) > 0 {
		schemas["ReferenceExtensionId"] = object{"type": "string", "enum": extensions}
		laneOptions = append(laneOptions, refSchema("ReferenceExtensionId"))
		kindOptions = append(kindOptions, refSchema("ReferenceExtensionId"))
		candidates = append(candidates, refSchema("ExtensionReferenceCandidate"))
	} else {
		delete(schemas, "ReferenceExtensionId")
		delete(schemas, "ExtensionReferenceCandidate")
	}
	input := at(schemas, "ConversationSubmitReference", "properties")
	result := at(schemas, "ReferenceSearchResult", "properties", "items", "items")
	if input == nil || result == nil || len(candidates) == 0 {
		return fmt.Errorf("incomplete reference search schema")
	}
	schemas["ReferenceSearchLane"] = object{"oneOf": laneOptions}
	input["kind"] = object{"oneOf": kindOptions}
	result["oneOf"] = candidates
	return nil
}

func refSchema(name string) object { return object{"$ref": "#/components/schemas/" + name} }
