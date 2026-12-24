package registry

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

type fixture struct {
	name     string
	register func(*Host) error
}

func (f fixture) Name() string           { return f.name }
func (f fixture) Register(h *Host) error { return f.register(h) }

func TestRegisterReturnsOnlySuccessfulOutputs(t *testing.T) {
	build := func(_ Env, n int) (int, error) {
		if n < 0 {
			return 42, errors.New("invalid input")
		}
		return n + 1, nil
	}
	out, err := Register(NewHost(), "provider", 41, build)
	if err != nil || out != 42 {
		t.Fatalf("output %d error %v", out, err)
	}
	if n, err := Register(NewHost(), "provider", -1, build); err == nil || n != 0 {
		t.Fatalf("failed constructor returned %d, %v", n, err)
	}
}

func TestLoadRejectsDuplicateNamesAndRegistrationErrors(t *testing.T) {
	ok := func(*Host) error { return nil }
	if err := NewHost().Load(fixture{"same", ok}, fixture{"same", ok}); err == nil {
		t.Fatal("duplicate plugin names must fail")
	}
	if err := NewHost().Load(fixture{"", ok}); err == nil {
		t.Fatal("an empty plugin name must fail")
	}
	broken := errors.New("broken")
	if err := NewHost().Load(fixture{"bad", func(*Host) error { return broken }}); !errors.Is(err, broken) {
		t.Fatalf("registration error = %v", err)
	}
}

func TestLifecycleOrder(t *testing.T) {
	var calls []string
	hook := func(name string, err error) func(context.Context) error {
		return func(context.Context) error {
			calls = append(calls, name)
			return err
		}
	}
	stopFailure := errors.New("stop failed")
	h := NewHost()
	err := h.Load(
		fixture{"a", func(h *Host) error {
			h.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
				return hook("stop a", nil), hook("start a", nil)(ctx)
			})
			return nil
		}},
		fixture{"b", func(h *Host) error {
			h.OnStart(func(ctx context.Context) (lifecycle.Stop, error) {
				return hook("stop b", stopFailure), hook("start b", nil)(ctx)
			})
			return nil
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.Stop(t.Context()); !errors.Is(err, stopFailure) {
		t.Fatalf("stop error = %v", err)
	}
	if want := []string{"start a", "start b", "stop b", "stop a"}; !slices.Equal(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestRollbackOnlyStartedFeatures(t *testing.T) {
	var stopped []string
	failure := errors.New("failed start")
	add := func(name string, err error) fixture {
		return fixture{name, func(h *Host) error {
			h.OnStart(func(context.Context) (lifecycle.Stop, error) {
				if err != nil {
					return nil, err
				}
				return func(context.Context) error { stopped = append(stopped, name); return nil }, nil
			})
			return nil
		}}
	}
	h := NewHost()
	err := h.Load(add("first", nil), add("failed", failure), add("last", nil))
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Start(t.Context()); !errors.Is(err, failure) {
		t.Fatalf("start error: %v", err)
	}
	if err = h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stopped, []string{"first"}) {
		t.Fatalf("stopped %v", stopped)
	}
	if h.Start(t.Context()) == nil || h.Load(add("late", nil)) == nil {
		t.Fatal("late mutation of a frozen host")
	}
}

func TestLifecycleRegistrationRequiresAnOwner(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("lifecycle registered outside assembly")
		}
	}()
	NewHost().OnStart(nil)
}

func TestAssemblyGuardsStartAndReentry(t *testing.T) {
	h := NewHost()
	err := h.Assemble(func() error {
		if !errors.Is(h.Start(t.Context()), ErrFrozen) || !errors.Is(h.Assemble(nil), ErrFrozen) {
			t.Fatal("assembly was reentered")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(h.Assemble(nil), ErrFrozen) {
		t.Fatal("late assembly")
	}
}

func TestAssemblyFailureCannotStartEarlierHooks(t *testing.T) {
	for _, duplicate := range []bool{true, false} {
		h := NewHost()
		started := false
		worker := fixture{"worker", func(h *Host) error {
			h.OnStart(func(context.Context) (lifecycle.Stop, error) { started = true; return nil, nil })
			return nil
		}}
		err := h.Assemble(func() error {
			if err := h.Load(worker); err != nil {
				return err
			}
			if duplicate {
				return h.Load(worker)
			}
			return errors.New("part installation failed")
		})
		if err == nil || !errors.Is(h.Start(t.Context()), ErrFrozen) || started {
			t.Fatal("invalid assembly started")
		}
	}
}

func TestPanickingRegistrationCannotBeStarted(t *testing.T) {
	h := NewHost()
	failure := errors.New("constructor panic")
	defer func() {
		if recover() != failure {
			t.Fatal("lost constructor panic")
		}
		if !errors.Is(h.Start(t.Context()), ErrFrozen) {
			t.Fatal("panicking assembly published outputs or remained open")
		}
	}()
	if err := h.Assemble(func() error {
		panic(failure)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCanceledStartupRollsBackPublishedBatch(t *testing.T) {
	h := NewHost()
	var published string
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := 0
	err := h.Assemble(func() error {
		var err error
		published, err = Register(h, "worker", "installed", func(env Env, value string) (string, error) {
			env.OnStart(func(context.Context) (lifecycle.Stop, error) {
				if published != value {
					t.Fatal("startup observed an incomplete batch")
				}
				cancel()
				return func(cleanup context.Context) error {
					stopped++
					if err := cleanup.Err(); err != nil {
						t.Errorf("cleanup inherited cancellation: %v", err)
					}
					return nil
				}, nil
			})
			return value, nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("startup error: %v", err)
	}
	if err := h.Stop(t.Context()); err != nil || stopped != 1 {
		t.Fatalf("cleanup called %d times: %v", stopped, err)
	}
}

func TestPanicDuringStandaloneRegister(t *testing.T) {
	h := NewHost()
	started := false
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		_, _ = Register(h, "broken", 1, func(env Env, _ int) (int, error) {
			env.OnStart(func(context.Context) (lifecycle.Stop, error) { started = true; return nil, nil })
			panic("constructor failed")
		})
	}()
	err := h.Start(t.Context())
	defer func() { _ = h.Stop(t.Context()) }()
	if started || !errors.Is(err, ErrFrozen) {
		t.Errorf("after panic: Start err=%v, failed plugin started=%v", err, started)
	}
}
