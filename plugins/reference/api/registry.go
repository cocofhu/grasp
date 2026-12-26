package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

type Contribution struct {
	Help  i18n.Key
	Kind  chatref.ReferenceKind
	Entry Entry
}

type Entry struct {
	Lane   chatref.SearchLane
	Source Source
	Key    func(chatref.Reference) string
	// File is present only for sources that authorize a pinned download.
	File func(context.Context, chatref.Reference) (attachments.FileRef, error)
}

// Registry retains registration order. A shared lane takes the search action
// of the first source registered for that lane.
type Registry struct {
	sources map[chatref.ReferenceKind]Entry
	lanes   map[chatref.SearchLane]Source
	order   []chatref.ReferenceKind
}

func (r *Registry) Register(kind chatref.ReferenceKind, entry Entry) error {
	if registry.IsNil(entry.Source) {
		return fmt.Errorf("reference source %q (%T) is nil", kind, entry.Source)
	}
	if r.sources == nil {
		r.sources = make(map[chatref.ReferenceKind]Entry)
		r.lanes = make(map[chatref.SearchLane]Source)
	}
	var unsetLane chatref.SearchLane
	if _, duplicate := r.sources[kind]; duplicate || kind == chatref.ReferenceKindUnset || entry.Key == nil || entry.Lane == unsetLane {
		return fmt.Errorf("invalid or duplicate reference source: %q", kind)
	}
	r.sources[kind] = entry
	r.order = append(r.order, kind)
	if _, found := r.lanes[entry.Lane]; !found {
		r.lanes[entry.Lane] = entry.Source
	}
	return nil
}

func (r *Registry) Lookup(kind chatref.ReferenceKind) (Entry, bool) {
	entry, ok := r.sources[kind]
	return entry, ok
}

func (r *Registry) Lane(lane chatref.SearchLane) (Source, bool) {
	source, ok := r.lanes[lane]
	return source, ok
}

func (r *Registry) Kinds() []chatref.ReferenceKind {
	return slices.Clone(r.order)
}

func ScopedKey(ref chatref.Reference) string {
	return string(ref.Kind) + "|" + ref.Target
}

func GitHubKey(ref chatref.Reference) string {
	return "github|" + strings.ToLower(ref.Target)
}

func DiscussionKey(ref chatref.Reference) string {
	return strings.ToLower(ScopedKey(ref))
}
