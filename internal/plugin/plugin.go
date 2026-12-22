// Package plugin defines how compiled-in feature plugins contribute to the core.
//
// gen-plugins lists the plugins selected by plugins.yaml. The composition root
// loads them into one Host, then reads each contribution through the typed
// Slot declared by the extension point that owns it. A Slot is identified by
// its Go value rather than a string key, so the plugin, the extension point and
// the composition root all import the definition package that declares it.
package plugin

import (
	"context"
	"errors"
	"fmt"
)

// Plugin is one compiled-in feature.
type Plugin interface {
	// Name matches the plugin's directory and plugins.yaml entry.
	Name() string
	// Register adds the plugin's contributions to the host.
	Register(*Host) error
}

// Host collects the contributions of the selected plugins.
type Host struct {
	values  map[any]any
	owners  map[any]string
	current string
	starts  []func(context.Context) error
	stops   []func(context.Context) error
	routes  []Route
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
	seen := make(map[string]bool)
	defer func() { h.current = "" }()
	for _, p := range plugins {
		name := p.Name()
		if name == "" || seen[name] {
			return fmt.Errorf("plugin name %q is empty or duplicated", name)
		}
		seen[name] = true
		h.current = name
		if err := p.Register(h); err != nil {
			return fmt.Errorf("register plugin %s: %w", name, err)
		}
	}
	return nil
}

// OnStart runs fn when the composition root starts the plugins.
func (h *Host) OnStart(fn func(context.Context) error) { h.starts = append(h.starts, fn) }

// OnStop runs fn, in reverse registration order, when the composition root stops the plugins.
func (h *Host) OnStop(fn func(context.Context) error) { h.stops = append(h.stops, fn) }

// Start runs the start hooks in registration order and stops at the first error.
func (h *Host) Start(ctx context.Context) error {
	for _, start := range h.starts {
		if err := start(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Stop runs every stop hook in reverse order and joins their errors.
func (h *Host) Stop(ctx context.Context) error {
	var errs []error
	for i := len(h.stops) - 1; i >= 0; i-- {
		errs = append(errs, h.stops[i](ctx))
	}
	return errors.Join(errs...)
}

// Slot is a single value of type T on the host. A plugin fills a slot that an
// extension point declares; the composition root fills a slot that a core
// module's api package declares for plugins to use.
type Slot[T any] struct{ name string }

// NewSlot declares a slot. Declare it once, in the extension point's definition package.
func NewSlot[T any](name string) *Slot[T] { return &Slot[T]{name: name} }

// Provide stores value for the slot. A second provider is an error.
func (s *Slot[T]) Provide(h *Host, value T) error {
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
