package clicatalog

import "slices"

// CompatibilityChain runs common and backend-specific steps in declaration order.
// A step without a backend applies once to every target, even an unbound one.
// Each stage owns its target and discards it on the first error.
type CompatibilityChain[T any] []struct {
	Backend Backend
	Apply   func(T) error
}

func (c CompatibilityChain[T]) Run(target T, backends ...Backend) error {
	for _, step := range c {
		if step.Backend != BackendUnset && !slices.Contains(backends, step.Backend) {
			continue
		}
		if err := step.Apply(target); err != nil {
			return err
		}
	}
	return nil
}
