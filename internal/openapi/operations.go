package openapi

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var parameter = regexp.MustCompile(`\{[^{}/]+\}`)
var ginParameter = regexp.MustCompile(`[:*]([a-zA-Z0-9_]+)`)

// OpenAPI Path Item Object keys use lower-case HTTP method names.
const (
	additionalOperations = "x-oai-additionalOperations"
	methodGet            = "get"
	methodHead           = "head"
	methodPost           = "post"
	methodPut            = "put"
	methodDelete         = "delete"
	methodPatch          = "patch"
	methodOptions        = "options"
	methodTrace          = "trace"
)

func pathPrefix(server object) (string, error) {
	raw, _ := server["url"].(string)
	variables, _ := server["variables"].(object)
	var missing []string
	address := parameter.ReplaceAllStringFunc(raw, func(placeholder string) string {
		name := placeholder[1 : len(placeholder)-1]
		variable, _ := variables[name].(object)
		value, ok := variable["default"].(string)
		if !ok {
			missing = append(missing, name)
		}
		return value
	})
	if len(missing) != 0 {
		return "", fmt.Errorf("server URL %q is missing defaults for %v", raw, missing)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return "", fmt.Errorf("invalid server URL %q: %w", address, err)
	}
	if address == "" || parsed.Opaque != "" || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid server base URL %q", address)
	}
	path := parsed.EscapedPath()
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return strings.TrimSuffix(path, "/"), nil
}

func prefixes(levels ...object) ([]string, error) {
	for _, level := range levels {
		raw, ok := level["servers"]
		if !ok {
			continue
		}
		servers, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("servers must be an array")
		}
		var paths []string
		for _, raw := range servers {
			server, _ := raw.(object)
			prefix, err := pathPrefix(server)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(paths, prefix) {
				paths = append(paths, prefix)
			}
		}
		if len(paths) > 0 {
			return paths, nil
		}
	}
	return []string{""}, nil
}

func methods(item object) (map[string]object, error) {
	found := map[string]object{}
	for method, value := range item {
		switch method {
		case methodGet, methodHead, methodPost, methodPut, methodDelete, methodPatch, methodOptions, methodTrace:
			op, ok := value.(object)
			if !ok {
				return nil, fmt.Errorf("%s operation must be an object", method)
			}
			found[strings.ToUpper(method)] = op
		case additionalOperations:
			extra, ok := value.(object)
			if !ok {
				return nil, fmt.Errorf("%s must map methods to operations", additionalOperations)
			}
			for verb, raw := range extra {
				if verb != "CONNECT" {
					return nil, fmt.Errorf("unsupported additional OpenAPI method %q", verb)
				}
				op, ok := raw.(object)
				if !ok {
					return nil, fmt.Errorf("%s operation must be an object", verb)
				}
				found[verb] = op
			}
		default:
			if strings.EqualFold(method, "CONNECT") {
				return nil, fmt.Errorf("register CONNECT in %s", additionalOperations)
			}
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("missing operations")
	}
	return found, nil
}

// Operations indexes effective routes, including operation-level server overrides.
// It is also used on small in-memory documents in the Gin contract tests.
func Operations(doc object) (map[string][]string, error) {
	return operations(doc, nil)
}

type operationIndex struct {
	tags        map[string][]string
	shapes, ids map[string]string
}

func operations(doc object, origins map[string]source) (map[string][]string, error) {
	paths, ok := doc[sectionPaths].(object)
	if !ok {
		return nil, fmt.Errorf("missing OpenAPI paths")
	}
	idx := operationIndex{tags: map[string][]string{}, shapes: map[string]string{}, ids: map[string]string{}}
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		src := origins[path]
		if !strings.HasPrefix(path, "/") {
			return nil, fmt.Errorf("%s: invalid OpenAPI path %q", src.file, path)
		}
		item, _ := paths[path].(object)
		ops, err := methods(item)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", src.file, path, err)
		}
		for _, method := range slices.Sorted(maps.Keys(ops)) {
			if err := idx.add(src, method, path, ops[method], item, doc); err != nil {
				return nil, err
			}
		}
	}
	return idx.tags, nil
}

func (idx *operationIndex) add(src source, method, path string, op, item, doc object) error {
	label := strings.TrimSpace(src.file + " " + method + " " + path)
	tags, _ := op["tags"].([]any)
	if len(tags) != 1 || (src.module != "" && tags[0] != src.module) {
		return fmt.Errorf("%s: expected module tag %q", label, src.module)
	}
	tag, _ := tags[0].(string)
	id, _ := op["operationId"].(string)
	if id == "" && src.file != "" {
		return fmt.Errorf("%s: missing operationId", label)
	}
	if prior, ok := idx.ids[id]; id != "" && ok {
		return fmt.Errorf("%s: duplicate operationId %q from %s", label, id, prior)
	}
	idx.ids[id] = label
	servers, err := prefixes(op, item, doc)
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	for _, prefix := range servers {
		key := method + " " + prefix + path
		shape := parameter.ReplaceAllString(key, "{}")
		if prior, ok := idx.shapes[shape]; ok {
			return fmt.Errorf("%s: duplicate effective OpenAPI operation %s from %s", label, key, prior)
		}
		idx.shapes[shape] = label
		idx.tags[key] = []string{tag}
		if src.routes != nil {
			if !src.routes[key] {
				return fmt.Errorf("%s: %s is not declared in plugins/%s/plugin.yaml", label, key, src.plugin)
			}
			delete(src.routes, key)
		}
	}
	return nil
}
