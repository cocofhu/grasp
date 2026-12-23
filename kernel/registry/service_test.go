package registry

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

func TestInstalledServicesRollback(t *testing.T) {
	t.Run("registration", func(t *testing.T) { checkServiceRollback(t, false) })
	t.Run("startup", func(t *testing.T) { checkServiceRollback(t, true) })
}

func checkServiceRollback(t *testing.T, duringStart bool) {
	t.Helper()
	failure := errors.New("constructor failed")
	cleanup := errors.New("cleanup failed")
	var events []string
	ctx, cancel := context.WithCancel(t.Context())
	decode := func(name string, target any) error { *target.(*string) = name; return nil }
	release := func(name string) lifecycle.Stop {
		return func(ctx context.Context) error {
			if ctx.Err() != nil {
				t.Error("cleanup saw cancellation")
			}
			events = append(events, "close "+name)
			if name == "second" {
				return cleanup
			}
			return nil
		}
	}
	build := func(env Env, fail bool) (string, error) {
		var name string
		if err := env.DecodeConfig(&name); err != nil {
			return "", err
		}
		events = append(events, "open "+name)
		env.OnStop(release(name))
		if fail && !duringStart {
			cancel()
			return "partial", failure
		}
		env.OnStart(func(context.Context) (lifecycle.Stop, error) {
			events = append(events, "start "+name)
			if fail {
				cancel()
				return release("worker " + name), failure
			}
			return release("worker " + name), nil
		})
		return name, nil
	}
	step := func(name string, fail bool) lifecycle.Step {
		return lifecycle.Step{Name: name, Start: func(ctx context.Context) (lifecycle.Stop, error) {
			value, stop, err := Open(ctx, decode, name, true, fail, build)
			if fail && value != "" || !fail && value != name {
				t.Errorf("unexpected result for %s: %q", name, value)
			}
			return stop, err
		}}
	}
	stop, err := lifecycle.Start(ctx, step("first", false), step("second", true))
	cancel()
	if stop != nil || !errors.Is(err, failure) || !errors.Is(err, cleanup) {
		t.Fatalf("rollback: %v", err)
	}
	want := []string{"open first", "start first", "open second"}
	if duringStart {
		want = append(want, "start second", "close worker second")
	}
	want = append(want, "close second", "close worker first", "close first")
	if !slices.Equal(want, events) {
		t.Fatalf("got %v, want %v", events, want)
	}
}

func TestServiceResourceContract(t *testing.T) {
	for _, owns := range []bool{false, true} {
		released := false
		value, stop, err := Open(t.Context(), nil, "example", owns, 0, func(env Env, _ int) (int, error) {
			if !owns {
				env.OnStop(func(context.Context) error { released = true; return nil })
			}
			return 42, nil
		})
		if err == nil || value != 0 {
			t.Fatal("accepted inconsistent resource declaration")
		}
		if stop != nil {
			if err := stop(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if released == owns {
			t.Fatal("lost cleanup")
		}
	}
	if _, _, err := Open[int, int](t.Context(), nil, "empty", false, 0, nil); err == nil {
		t.Fatal("missing constructor accepted")
	}
}

func TestOnStopOnlyDuringServiceRegistration(t *testing.T) {
	var saved Env
	_, stop, err := Open(t.Context(), nil, "example", false, 0, func(env Env, _ int) (int, error) { saved = env; return 1, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("accepted cleanup after registration")
		}
	}()
	saved.OnStop(func(context.Context) error { return nil })
}

func TestMultipleStartHooks(t *testing.T) {
	h := NewHost()
	var events []int
	_, err := Register(h, "test", 0, func(env Env, _ int) (int, error) {
		for i := 1; i <= 2; i++ {
			env.OnStart(func(context.Context) (lifecycle.Stop, error) {
				events = append(events, i)
				return func(context.Context) error { events = append(events, -i); return nil }, nil
			})
		}
		return 0, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(events, []int{1, 2, -2, -1}) {
		t.Fatal(events)
	}
}

func TestPanickingServiceRollsBack(t *testing.T) {
	for _, when := range []string{"constructor", "hook"} {
		t.Run(when, func(t *testing.T) {
			var released []string
			defer func() {
				if got := recover(); got != when {
					t.Errorf("panic = %v", got)
				}
				if !slices.Equal(released, []string{"b", "a"}) {
					t.Errorf("released %v", released)
				}
			}()
			step := func(name string) lifecycle.Step {
				return lifecycle.Step{Name: name, Start: func(ctx context.Context) (lifecycle.Stop, error) {
					_, stop, err := Open(ctx, nil, name, true, 0, func(env Env, n int) (int, error) {
						env.OnStop(func(context.Context) error { released = append(released, name); return nil })
						if name == "b" {
							if when == "constructor" {
								panic(when)
							}
							env.OnStart(func(context.Context) (lifecycle.Stop, error) { panic(when) })
						}
						return n, nil
					})
					return stop, err
				}}
			}
			_, _ = lifecycle.Start(t.Context(), step("a"), step("b"))
		})
	}
}
