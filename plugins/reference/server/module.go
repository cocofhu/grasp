package reference

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/source/artifact"
	"github.com/cocofhu/grasp/plugins/reference/source/githubdiscussion"
	"github.com/cocofhu/grasp/plugins/reference/source/githubissue"
	"github.com/cocofhu/grasp/plugins/reference/source/githubpr"
	"github.com/cocofhu/grasp/plugins/reference/source/solo"
)

const maxReferences = 5

// Plugin returns the built-in reference feature.
func Plugin() plugin.Plugin { return feature{} }

type feature struct{}

func (feature) Name() string { return "reference" }

// Register provides the reference service to the core reference API.
func (feature) Register(h *plugin.Host) error {
	artifacts, ok := artifactapi.References.Get(h)
	if !ok {
		return errors.New("the core did not provide the artifact references capability")
	}
	sourceActions := artifactActions(artifacts)
	return api.Implementation.Provide(h, func(bindings api.Bindings) api.Module { return newModule(bindings, sourceActions) })
}

type module struct {
	registry api.Registry
}

func newModule(bindings api.Bindings, artifacts api.Actions) *module {
	m := &module{}
	m.registry.Register(api.SoloReference, solo.New(bindings.Solo))
	m.registry.Register(api.IssueReference, githubissue.New(bindings.Issue))
	m.registry.Register(api.PullReference, githubpr.New(bindings.Pull))
	m.registry.Register(api.DiscussionReference, githubdiscussion.New(bindings.Discussion))
	m.registry.Register(api.ArtifactReference, artifact.New(artifacts))
	return m
}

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
	return m.existingReferenceSource(req.Reference.Kind).Read(ctx, req)
}

func (m *module) Describe(ctx context.Context, req api.DisplayRequest) api.Display {
	return m.existingReferenceSource(req.Reference.Kind).Describe(ctx, req)
}

func (m *module) existingReferenceSource(kind api.ReferenceKind) api.Source {
	if entry, ok := m.registry.Lookup(kind); ok {
		return entry.Source
	}
	// Older attached references with an unrecognized kind use the issue hint.
	fallback, _ := m.registry.Lookup(api.IssueReference)
	return fallback.Source
}
