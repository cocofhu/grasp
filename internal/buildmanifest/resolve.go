package buildmanifest

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// All ownership checks run before emitting files. Independent plugins retain
// profile order. Services are singletons, whereas extension points can be shared.
type graph struct {
	bindings                 map[string][]string
	plugins                  map[string]Plugin
	services, schemas, tools map[string]string
	routes                   map[string]routeBranch
	visiting                 []string
	emitted                  map[string]bool
	order                    []Plugin
}

func resolve(s Selection, plugins []Plugin) ([]Plugin, error) {
	return order(s, plugins, nil)
}

// OrderWithBindings merges feature output dependencies with the selected
// manifest graph. A wiring edge never grants permission to import a package.
func OrderWithBindings(plugins []Plugin, bindings map[string][]string) ([]Plugin, error) {
	return order(Selection{}, plugins, bindings)
}

func order(s Selection, plugins []Plugin, bindings map[string][]string) ([]Plugin, error) {
	const strict = "strict"
	if s.Checks != "" && s.Checks != strict {
		return nil, fmt.Errorf("unknown build checks %q", s.Checks)
	}
	g := graph{bindings: bindings, schemas: map[string]string{}, plugins: map[string]Plugin{}, services: map[string]string{}, tools: map[string]string{}, routes: make(map[string]routeBranch), emitted: map[string]bool{}}
	for _, p := range plugins {
		if err := g.add(p, s); err != nil {
			return nil, fmt.Errorf("plugin %s: %w", p.Name, err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Parts)) {
		if _, ok := g.plugins[name]; !ok {
			return nil, fmt.Errorf("parts selected for missing plugin %q", name)
		}
	}
	for _, p := range plugins {
		if err := g.visit(p.Name); err != nil {
			return nil, err
		}
	}
	return g.order, nil
}

func (g *graph) add(p Plugin, s Selection) error {
	if !p.Service && (p.Inputs || p.OwnsResources) {
		return fmt.Errorf("inputs or resource ownership require a service")
	}
	if _, exists := g.plugins[p.Name]; exists {
		return fmt.Errorf("duplicate plugin %q", p.Name)
	}
	if err := checkNames("export", p.Exports, pluginName.MatchString); err != nil {
		return err
	}
	if err := checkNames("dependency", slices.Concat(p.Requires, p.Optional, p.Imports), pluginName.MatchString); err != nil {
		return err
	}
	for _, service := range p.Exports {
		if err := claim(g.services, "service", service, p.Name); err != nil {
			return err
		}
	}
	if err := g.addSchemas(p); err != nil {
		return err
	}
	for _, tool := range p.Tools {
		if !toolID.MatchString(tool.Name) || !slices.Contains([]string{"artifacts", "files", "collaboration", "conversation"}, tool.Group) {
			return fmt.Errorf("invalid tool %q or group %q", tool.Name, tool.Group)
		}
		if err := claim(g.tools, "tool", tool.Name, p.Name); err != nil {
			return err
		}
	}
	for _, route := range p.Routes {
		if err := g.claimRoute(route, p.Name); err != nil {
			return err
		}
	}
	selected, err := selectParts(p, s)
	if err != nil {
		return err
	}
	p.Parts = selected
	g.plugins[p.Name] = p
	return nil
}

func selectParts(p Plugin, s Selection) ([]string, error) {
	if err := checkNames("part", p.Parts, pluginName.MatchString); err != nil {
		return nil, err
	}
	selected, ok := s.Parts[p.Name]
	if !ok {
		return p.Parts, nil
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("empty part selection")
	}
	if err := checkNames("selected part", selected, pluginName.MatchString); err != nil {
		return nil, err
	}
	for _, name := range selected {
		if !slices.Contains(p.Parts, name) {
			return nil, fmt.Errorf("unknown part %q", name)
		}
	}
	return selected, nil
}

func claim(owners map[string]string, kind, key, name string) error {
	if other, exists := owners[key]; exists {
		return fmt.Errorf("duplicate %s %q owned by %s and %s", kind, key, other, name)
	}
	owners[key] = name
	return nil
}

type routeBranch struct {
	owner            string
	child, parameter routeClaim
}

type routeClaim struct {
	owner, route, segment string
}

// Each method has its own Gin tree. A parent can have several static children
// and one consistently named parameter, or a single catch-all. Remember one
// witness for each constraint so diagnostics identify both declarations.
func (g *graph) claimRoute(route, owner string) error {
	method, raw, _ := strings.Cut(route, " ")
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE"}, method) || !strings.HasPrefix(raw, "/") || path.Clean(raw) != raw || strings.ContainsAny(raw, " ?#\\\r\n\t") {
		return fmt.Errorf("invalid route %q", route)
	}
	prefix := method + " "
	segments := strings.Split(raw[1:], "/")
	for i, seg := range segments {
		if err := g.claimChild(prefix, routeClaim{owner, route, seg}, i == len(segments)-1); err != nil {
			return err
		}
		prefix += "/" + seg
	}
	leaf := g.routes[route]
	if leaf.owner != "" {
		return fmt.Errorf("duplicate route %q owned by %s and %s", route, leaf.owner, owner)
	}
	leaf.owner = owner
	g.routes[route] = leaf
	return nil
}

func (g *graph) claimChild(prefix string, current routeClaim, last bool) error {
	conflict := func(old routeClaim) error {
		return fmt.Errorf("duplicate route prefix for %q owned by %s conflicts with %q owned by %s", current.route, current.owner, old.route, old.owner)
	}
	seg := current.segment
	branch := g.routes[prefix]
	if branch.child.route != "" && (strings.HasPrefix(branch.child.segment, "*") || strings.HasPrefix(seg, "*")) {
		return conflict(branch.child)
	}
	branch.child = current
	g.routes[prefix] = branch
	at := strings.IndexAny(seg, ":*")
	if at < 0 {
		return nil
	}
	if len(seg) == at+1 || strings.ContainsAny(seg[at+1:], ":*") || seg[at] == '*' && (at != 0 || !last) {
		return fmt.Errorf("invalid wildcard in route %q", current.route)
	}
	// Gin permits a static prefix within a parameter segment, e.g. /v:version.
	key := prefix + "/" + seg[:at+1]
	node := g.routes[key]
	if node.parameter.route != "" && node.parameter.segment != seg {
		return conflict(node.parameter)
	}
	node.parameter = current
	g.routes[key] = node
	return nil
}

func (g *graph) visit(name string) error {
	if g.emitted[name] {
		return nil
	}
	if i := slices.Index(g.visiting, name); i >= 0 {
		return fmt.Errorf("dependency cycle: %s -> %s", strings.Join(g.visiting[i:], " -> "), name)
	}
	g.visiting = append(g.visiting, name)
	p := g.plugins[name]
	for _, service := range slices.Concat(p.Requires, p.Optional) {
		owner, exists := g.services[service]
		if !exists && slices.Contains(p.Optional, service) {
			continue
		}
		if !exists {
			return fmt.Errorf("%s -> missing service %q", strings.Join(g.visiting, " -> "), service)
		}
		if err := g.visit(owner); err != nil {
			return err
		}
	}
	// A direct Go import needs its owner in the graph but is not an
	// argument to the service constructor. Optional code uses an injected port.
	for _, owner := range slices.Concat(p.Imports, g.bindings[name]) {
		if _, ok := g.plugins[owner]; !ok {
			return fmt.Errorf("%s -> missing imported plugin %q", strings.Join(g.visiting, " -> "), owner)
		}
		if err := g.visit(owner); err != nil {
			return err
		}
	}
	g.visiting = g.visiting[:len(g.visiting)-1]
	g.emitted[name] = true
	g.order = append(g.order, p)
	return nil
}

func (g *graph) addSchemas(p Plugin) error {
	if err := checkNames("schema", p.Schemas, func(dir string) bool {
		if dir != "plugins/"+p.Name && !strings.HasPrefix(dir, "plugins/"+p.Name+"/") {
			return false
		}
		for name := range strings.SplitSeq(dir, "/") {
			if !pluginName.MatchString(name) {
				return false
			}
		}
		return true
	}); err != nil {
		return err
	}
	if p.TenantProvider != "" {
		if !slices.Contains(p.Seeds, p.TenantProvider) {
			return fmt.Errorf("tenant provider %q must own a seed", p.TenantProvider)
		}
		if err := claim(g.schemas, "tenant provider", "@tenant", p.Name); err != nil {
			return err
		}
	}
	if err := checkNames("seed", p.Seeds, func(dir string) bool { return slices.Contains(p.Schemas, dir) }); err != nil {
		return err
	}
	for _, schema := range p.Schemas {
		if err := claim(g.schemas, "schema", schema, p.Name); err != nil {
			return err
		}
	}
	return nil
}
