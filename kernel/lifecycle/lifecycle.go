// Package lifecycle starts components in the order fixed by the build and
// unwinds acquired resources in reverse order, including on partial startup.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// ListenerKey identifies a pre-bound net.Listener by its configured address
// in a startup context. A component that accepts it takes over its lifetime.
type ListenerKey string

// Stop releases one resource or a whole assembly.
type Stop func(context.Context) error

// Step returns the release function for resources it has acquired. A partial
// acquisition may return both a release function and an error.
type Step struct {
	Name  string
	Start func(context.Context) (Stop, error)
}

// releaseStep isolates a broken hook so all earlier resources are released.
// The caller retains the error across concurrent and repeated stops.
func releaseStep(ctx context.Context, stop Stop) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("cleanup panic: %v", v)
		}
	}()
	return stop(ctx)
}

// Start returns a concurrent-safe, idempotent release function on success.
// Rollback ignores startup cancellation so that cleanup can still do I/O.
func Start(ctx context.Context, steps ...Step) (Stop, error) {
	seen := make(map[string]bool, len(steps))
	for _, step := range steps {
		if step.Name == "" || step.Start == nil || seen[step.Name] {
			return nil, fmt.Errorf("invalid or duplicate lifecycle step %q", step.Name)
		}
		seen[step.Name] = true
	}
	var stops []Stop
	var once sync.Once
	var result error
	release := func(ctx context.Context) error {
		once.Do(func() {
			for i, stop := range slices.Backward(stops) {
				if stop != nil {
					if err := releaseStep(ctx, stop); err != nil {
						result = errors.Join(result, fmt.Errorf("stop %s: %w", steps[i].Name, err))
					}
				}
			}
		})
		return result
	}
	// If a constructor panics, unwind all earlier steps before the panic
	// reaches the caller. Ordinary failures also report cleanup errors.
	started := false
	defer func() {
		if !started {
			_ = release(context.WithoutCancel(ctx))
		}
	}()
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, release(context.WithoutCancel(ctx)))
		}
		stop, err := step.Start(ctx)
		stops = append(stops, stop)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("start %s: %w", step.Name, err), release(context.WithoutCancel(ctx)))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, release(context.WithoutCancel(ctx)))
	}
	started = true
	return release, nil
}
