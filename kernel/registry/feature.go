package registry

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

// Env scopes configuration and lifecycle registration to the current plugin.
type Env struct {
	host    *Host
	name    string
	release *lifecycle.Stop
}

// NewConfiguredHost decodes each feature's private configuration on demand.
func NewConfiguredHost(decode func(string, any) error) *Host {
	h := NewHost()
	h.decode = decode
	return h
}

// DecodeConfig overlays the plugin's settings onto its own defaults.
func (e Env) DecodeConfig(target any) error {
	if e.host.decode == nil {
		return nil
	}
	return e.host.decode(e.name, target)
}

// OnStart records one acquisition and its matching cleanup under this feature's name.
func (e Env) OnStart(start func(context.Context) (lifecycle.Stop, error)) {
	if e.host.current != e.name {
		panic("lifecycle registration outside plugin assembly")
	}
	e.host.OnStart(start)
}

// Register runs an explicitly wired entry under the same ownership and freeze
// rules as Host.Load. A failed registration never returns partial outputs.
func Register[I, O any](h *Host, name string, in I, build func(Env, I) (O, error)) (O, error) {
	var out O
	err := h.Load(feature{name: name, run: func(env Env) error {
		if build == nil {
			return errors.New("missing feature constructor")
		}
		result, err := build(env, in)
		if err == nil {
			out = result
		}
		return err
	}})
	return out, err
}

type feature struct {
	name string
	run  func(Env) error
}

func (p feature) Name() string           { return p.name }
func (p feature) Register(h *Host) error { return p.run(Env{host: h, name: p.name}) }
