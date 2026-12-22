package reference

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/reference/api"
)

const maxReferences = 5

// Install binds one selected source family. The generated constructor supplies
// only the compiled implementations, with no name lookup at runtime.
type Install func(*plugin.Host) ([]api.Contribution, error)

func Plugin(parts ...Install) plugin.Plugin { return feature{parts} }

type feature struct{ parts []Install }

func (feature) Name() string { return "reference" }

func (f feature) Register(h *plugin.Host) error {
	module := &module{}
	for _, install := range f.parts {
		contributions, err := install(h)
		if err != nil {
			return err
		}
		for _, source := range contributions {
			module.registry.Register(source.Kind, source.Entry)
		}
	}
	if err := module.handleSearch(h); err != nil {
		return err
	}
	return api.Implementation.Provide(h, module)
}

type module struct{ registry api.Registry }

func (m *module) Search(ctx context.Context, scope api.Scope, q api.SearchQuery) (api.SearchResult, error) {
	source, ok := m.registry.Lane(q.Lane)
	if !ok {
		return api.SearchResult{}, api.UnsupportedLane(q)
	}
	return source.Search(ctx, scope, q)
}

func (m *module) Prepare(ctx context.Context, scope api.Scope, inputs []api.ReferenceInput) ([]api.Reference, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	out := make([]api.Reference, 0, len(inputs))
	for _, input := range inputs {
		input.Kind, input.Target = strings.TrimSpace(input.Kind), strings.TrimSpace(input.Target)
		kind := api.ReferenceKind(input.Kind)
		source, ok := m.registry.Lookup(kind)
		if !ok {
			return nil, api.UnsupportedKind(kind)
		}
		ref, err := source.Source.Prepare(ctx, scope, input)
		if err != nil {
			return nil, err
		}
		key := api.ScopedKey(ref)
		if resolved, ok := m.registry.Lookup(ref.Kind); ok {
			key = resolved.Key(ref)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(out) == maxReferences {
			return nil, api.TooManyReferences(maxReferences)
		}
		ref.ID, ref.CreatedAt = newID(), time.Now()
		out = append(out, ref)
	}
	return out, nil
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "ref-" + hex.EncodeToString(b[:])
}

func (m *module) Pin(ctx context.Context, scope api.Scope, refs []api.Reference) []api.Reference {
	if len(refs) == 0 {
		return nil
	}
	out := append([]api.Reference(nil), refs...)
	for i, ref := range out {
		if entry, ok := m.registry.Lookup(ref.Kind); ok {
			out[i] = entry.Source.Pin(ctx, scope, ref)
		}
	}
	return out
}

func (m *module) Read(ctx context.Context, req api.ReadRequest) (api.HistoryPage, error) {
	entry, ok := m.registry.Lookup(req.Reference.Kind)
	if !ok {
		return api.HistoryPage{}, api.UnsupportedKind(req.Reference.Kind)
	}
	return entry.Source.Read(ctx, req)
}

func (m *module) Describe(ctx context.Context, req api.DisplayRequest) api.Display {
	entry, ok := m.registry.Lookup(req.Reference.Kind)
	if !ok {
		return api.Display{}
	}
	return entry.Source.Describe(ctx, req)
}
