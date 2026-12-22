// Package plugin defines how compiled-in feature plugins contribute to the core.
//
// gen-plugins lists the plugins selected by profiles/full.yaml. The composition root
// loads them into one Host, then reads each contribution through the typed
// Slot declared by the extension point that owns it. A Slot is identified by
// its Go value rather than a string key, so the plugin, the extension point and
// the composition root all import the definition package that declares it.
package plugin

import (
	"context"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

// Plugin is one compiled-in feature.
type Plugin interface {
	// Name matches the plugin's directory and profiles/full.yaml entry.
	Name() string
	// Register adds the plugin's contributions to the host.
	Register(*Host) error
}

// Host collects the contributions of the selected plugins.
type Host struct {
	values     map[any]any
	owners     map[any]string
	current    string
	steps      []lifecycle.Step
	release    lifecycle.Stop
	frozen     bool
	registered map[string]bool
	routes     []Route
}

// NewHost returns an empty host. The composition root provides the core
// capability slots on it before loading the plugins.
func NewHost() *Host {
	return &Host{values: make(map[any]any), owners: make(map[any]string)}
}

// Load creates a host and registers plugins in order.
func Load(plugins ...Plugin) (*Host, error) {
	h := NewHost()
	if err := h.Load(plugins...); err != nil {
		return nil, err
	}
	return h, nil
}

// Load registers plugins in order. Names must be unique.
func (h *Host) Load(plugins ...Plugin) error {
	if h.frozen || h.current != "" {
		return errors.New("plugin registrations are closed")
	}
	if h.registered == nil {
		h.registered = make(map[string]bool, len(plugins))
	}
	seen := h.registered
	defer func() { h.current = "" }()
	for _, p := range plugins {
		name := p.Name()
		if name == "" || seen[name] {
			return fmt.Errorf("plugin name %q is empty or duplicated", name)
		}
		seen[name] = true
		h.current = name
		if err := p.Register(h); err != nil {
			h.frozen = true
			return fmt.Errorf("register plugin %s: %w", name, err)
		}
	}
	return nil
}

// OnStart pairs an acquisition with the release returned by that acquisition.
func (h *Host) OnStart(start func(context.Context) (lifecycle.Stop, error)) {
	if h.current == "" || h.frozen {
		panic("lifecycle registration outside plugin assembly")
	}
	h.steps = append(h.steps, lifecycle.Step{Name: h.current, Start: start})
}

// Start freezes contributions before any background work can observe them.
func (h *Host) Start(ctx context.Context) error {
	if h.frozen {
		return errors.New("plugin host already started")
	}
	h.frozen = true
	release, err := lifecycle.Start(ctx, h.steps...)
	h.release = release
	return err
}

// Stop only releases resources acquired by a successful Start.
func (h *Host) Stop(ctx context.Context) error {
	if h.release == nil {
		return nil
	}
	return h.release(ctx)
}

// Slot is a single value of type T on the host. A plugin fills a slot that an
// extension point declares; the composition root fills a slot that a core
// module's api package declares for plugins to use.
type Slot[T any] struct{ name string }

// NewSlot declares a slot. Declare it once, in the extension point's definition package.
func NewSlot[T any](name string) *Slot[T] { return &Slot[T]{name: name} }

// Provide stores value for the slot. A second provider is an error.
func (s *Slot[T]) Provide(h *Host, value T) error {
	if h.frozen {
		return errors.New("plugin registrations are closed")
	}
	if owner, ok := h.owners[s]; ok {
		if owner == "" {
			owner = "the core"
		}
		return fmt.Errorf("slot %s is already provided by %s", s.name, owner)
	}
	h.values[s] = value
	h.owners[s] = h.current
	return nil
}

// Get returns the provided value. A nil host has no contributions.
func (s *Slot[T]) Get(h *Host) (T, bool) {
	var zero T
	if h == nil {
		return zero, false
	}
	value, ok := h.values[s].(T)
	if !ok {
		return zero, false
	}
	return value, true
}
