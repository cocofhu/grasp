package registry

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

// OnStop owns an early resource as soon as it is acquired, including one
// returned with a constructor error. Other plugins acquire work in OnStart.
func (e Env) OnStop(stop lifecycle.Stop) {
	if e.release == nil || e.host.current != e.name || *e.release != nil || stop == nil {
		panic("invalid service cleanup registration")
	}
	*e.release = stop
}

// Open is one step of the installation lifecycle. Each service is ready before
// the next constructor runs. The enclosing lifecycle also rolls back a failed
// step that returned a live resource.
func Open[I, O any](ctx context.Context, decode func(string, any) error, name string, owns bool, in I, build func(Env, I) (O, error)) (O, lifecycle.Stop, error) {
	if build == nil {
		var zero O
		return zero, nil, errors.New("missing service constructor")
	}
	h := NewConfiguredHost(decode)
	var release lifecycle.Stop
	// Until Open returns a stop function, no enclosing step can release the
	// resource registered during construction. Unwind it if a hook panics.
	returned := false
	defer func() {
		if !returned && release != nil {
			_ = release(context.WithoutCancel(ctx))
		}
	}()
	out, err := Register(h, name, in, func(env Env, in I) (O, error) {
		env.release = &release
		return build(env, in)
	})
	if err == nil && owns != (release != nil) {
		err = errors.New("service cleanup does not match ownsResources")
	}
	if err == nil {
		err = h.Start(ctx)
	}
	returned = true
	if err != nil {
		var zero O
		return zero, release, err
	}
	return out, func(ctx context.Context) error {
		err := h.Stop(ctx)
		if release != nil {
			err = errors.Join(err, release(ctx))
		}
		return err
	}, nil
}
