package openapi

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Project validates all references before pruning, including those originating
// in unused components. Security requirements name schemes without using $ref.
func (b *Bundle) Project() error {
	if err := b.resolve(true); err != nil {
		return err
	}
	enabled := map[string]bool{}
	for _, tags := range b.Operations {
		for _, name := range tags {
			enabled[name] = true
		}
	}
	if tags, ok := b.Document["tags"].([]any); ok {
		b.Document["tags"] = slices.DeleteFunc(tags, func(value any) bool {
			tag, _ := value.(object)
			name, _ := tag["name"].(string)
			return !enabled[name]
		})
	}
	return nil
}

// SelectSchemas keeps a closed set of data types for reading records across
// products. No operations or credentials are exposed by a schema-only bundle.
func (b *Bundle) SelectSchemas(names []string) error {
	b.Document = object{
		"openapi": b.Document["openapi"], "info": b.Document["info"], sectionPaths: object{},
		sectionComponents: b.Document[sectionComponents],
	}
	b.Operations = nil
	return b.resolve(true, names...)
}

func componentRef(group, name string) string {
	return "#/" + sectionComponents + "/" + group + "/" + name
}

type references struct {
	components object
	sources    map[string]string
	visited    map[string]bool
}

func (b *Bundle) resolve(prune bool, schemas ...string) error {
	components, _ := b.Document[sectionComponents].(object)
	r := references{components: components, sources: b.components, visited: map[string]bool{}}
	for _, name := range schemas {
		if err := r.follow(componentRef(groupSchemas, name), "selected schemas"); err != nil {
			return err
		}
	}
	paths, _ := b.Document[sectionPaths].(object)
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if err := r.walk(paths[path], b.pathFiles[path]+" "+path); err != nil {
			return err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.Document)) {
		if key == sectionComponents || key == sectionPaths {
			continue
		}
		if err := r.walk(b.Document[key], "document.yaml#/"+key); err != nil {
			return err
		}
	}
	reachable := maps.Clone(r.visited)
	for _, group := range slices.Sorted(maps.Keys(components)) {
		items, _ := components[group].(object)
		for _, name := range slices.Sorted(maps.Keys(items)) {
			ref := componentRef(group, name)
			if err := r.follow(ref, b.components[ref]); err != nil {
				return err
			}
		}
	}
	if prune {
		pruneComponents(components, reachable)
	}
	return nil
}

func pruneComponents(components object, reachable map[string]bool) {
	for group, value := range components {
		items, _ := value.(object)
		for name := range items {
			if !reachable[componentRef(group, name)] {
				delete(items, name)
			}
		}
		if len(items) == 0 {
			delete(components, group)
		}
	}
}

func (r *references) follow(ref, from string) error {
	// Each source contributes named entries, never external documents.
	parts := strings.Split(ref, "/")
	if len(parts) != 4 || parts[0] != "#" || parts[1] != sectionComponents {
		return fmt.Errorf("%s: unsupported OpenAPI reference %q (expected a local component)", from, ref)
	}
	if r.visited[ref] {
		return nil
	}
	entries, _ := r.components[parts[2]].(object)
	target, ok := entries[parts[3]].(object)
	if !ok {
		return fmt.Errorf("%s: unresolved OpenAPI reference %q", from, ref)
	}
	r.visited[ref] = true
	return r.walk(target, r.sources[ref]+" "+ref)
}

func (r *references) walk(value any, from string) error {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if err := r.walk(item, from); err != nil {
				return err
			}
		}
	case object:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			var err error
			if key == fieldReference {
				ref, _ := v[key].(string)
				err = r.follow(ref, from)
			} else if requirements, ok := v[key].([]any); key == fieldSecurity && ok {
				err = r.security(requirements, from)
			} else {
				err = r.walk(v[key], from+"/"+key)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *references) security(requirements []any, from string) error {
	for _, requirement := range requirements {
		schemes, _ := requirement.(object)
		for _, name := range slices.Sorted(maps.Keys(schemes)) {
			if err := r.follow(componentRef(groupSecuritySchemes, name), from); err != nil {
				return err
			}
		}
	}
	return nil
}
