package registry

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
	decode     func(string, any) error
	assembling bool
	current    string
	steps      []lifecycle.Step
	release    lifecycle.Stop
	frozen     bool
	registered map[string]bool
}

// NewHost returns an empty host without private configuration.
func NewHost() *Host {
	return &Host{}
}

// Load creates a host and registers plugins in order.
func Load(plugins ...Plugin) (*Host, error) {
	h := NewHost()
	if err := h.Load(plugins...); err != nil {
		return nil, err
	}
	return h, nil
}

// Assemble runs a batch of constructors, part installers and output checks.
// A failed or panicking constructor permanently closes the host. Its hooks
// must never run, even if the caller recovers the panic.
func (h *Host) Assemble(register func() error) error {
	if h.frozen || h.assembling || h.current != "" {
		return ErrFrozen
	}
	h.assembling = true
	completed := false
	defer func() {
		h.assembling = false
		if !completed {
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
	completed = true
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
	if h.frozen || h.assembling || h.current != "" {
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
