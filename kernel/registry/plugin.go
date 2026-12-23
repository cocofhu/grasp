package registry

import (
	"context"
	"errors"
	"fmt"
	"maps"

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
	decode     func(string, any) error
	values     map[any]entry[any]
	pending    map[any]entry[any]
	current    string
	steps      []lifecycle.Step
	release    lifecycle.Stop
	frozen     bool
	registered map[string]bool
}

// NewHost returns an empty host without private configuration.
func NewHost() *Host {
	return &Host{values: make(map[any]entry[any])}
}

// Load creates a host and registers plugins in order.
func Load(plugins ...Plugin) (*Host, error) {
	h := NewHost()
	if err := h.Load(plugins...); err != nil {
		return nil, err
	}
	return h, nil
}

// Assemble publishes the batch's slots together after all typed constructors,
// part installers and output checks succeed. Failure invalidates the host,
// including any lifecycle hooks recorded by a partially registered batch.
func (h *Host) Assemble(register func() error) error {
	if h.frozen || h.pending != nil || h.current != "" {
		return ErrFrozen
	}
	h.pending = make(map[any]entry[any], len(h.values))
	maps.Copy(h.pending, h.values)
	// Leave a failed or panicking batch permanently closed even if the
	// caller recovers. OnStart hooks may hold references to staged values.
	defer func() {
		if h.pending != nil {
			h.pending = nil
			h.frozen = true
		}
	}()
	if register == nil {
		return errors.New("missing registration batch")
	}
	if err := register(); err != nil {
		return err
	}
	if h.frozen {
		return ErrFrozen
	}
	h.values, h.pending = h.pending, nil
	return nil
}

// Load registers plugins in order. Names must be unique.
func (h *Host) Load(plugins ...Plugin) error {
	if h.frozen || h.current != "" {
		return ErrFrozen
	}
	if h.registered == nil {
		h.registered = make(map[string]bool, len(plugins))
	}
	seen := h.registered
	// A constructor can publish hooks before panicking. Even a caller
	// that recovers must never start a partially registered host.
	completed := false
	defer func() {
		h.current = ""
		if !completed {
			h.frozen = true
		}
	}()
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
	completed = true
	return nil
}

// OnStart pairs an acquisition with the release returned by that acquisition.
func (h *Host) OnStart(start func(context.Context) (lifecycle.Stop, error)) {
	if h.current == "" || h.frozen {
		panic("lifecycle registration outside plugin assembly")
	}
	// A plugin may own multiple independent acquisitions. The sequence also
	// keeps each lifecycle step unique without changing plugin identity.
	name := fmt.Sprintf("%s[%d]", h.current, len(h.steps))
	h.steps = append(h.steps, lifecycle.Step{Name: name, Start: start})
}

// Start freezes contributions before any background work can observe them.
func (h *Host) Start(ctx context.Context) error {
	if h.frozen || h.pending != nil || h.current != "" {
		return ErrFrozen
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

// Slot holds a host-facing capability published by one plugin.
type Slot[T any] struct{ name string }

// NewSlot declares a slot. Declare it once, in the extension point's definition package.
func NewSlot[T any](name string) *Slot[T] { return &Slot[T]{name: name} }

// Publish binds a host-facing value during the owning plugin's registration.
// Other plugin constructors receive their dependencies directly through Inputs.
func (s *Slot[T]) Publish(env Env, value T) error {
	if env.host == nil || env.host.current != env.name {
		return ErrFrozen
	}
	return s.Provide(env.host, value)
}

// Provide stores value for the slot. A second provider is an error.
func (s *Slot[T]) Provide(h *Host, value T) error {
	if h.frozen {
		return ErrFrozen
	}
	values := h.values
	if h.pending != nil {
		values = h.pending
	}
	if existing, ok := values[s]; ok {
		owner := existing.owner
		if owner == "" {
			owner = "the core"
		}
		return fmt.Errorf("slot %s is already provided by %s", s.name, owner)
	}
	values[s] = entry[any]{owner: h.current, value: value}
	return nil
}

// Get returns the provided value. A nil host has no contributions.
func (s *Slot[T]) Get(h *Host) (T, bool) {
	var zero T
	if h == nil {
		return zero, false
	}
	value, ok := h.values[s].value.(T)
	if !ok {
		return zero, false
	}
	return value, true
}
