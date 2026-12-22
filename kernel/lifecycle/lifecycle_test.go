package lifecycle

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRollbackOfPartialStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	startErr := errors.New("acquisition failed")
	stopErr := errors.New("close failed")
	var log []string
	step := func(name string, fail bool) Step {
		return Step{name, func(context.Context) (Stop, error) {
			log = append(log, "start "+name)
			release := func(cleanup context.Context) error {
				if cleanup.Err() != nil {
					t.Fatal("rollback inherited a canceled startup context")
				}
				log = append(log, "stop "+name)
				if fail {
					return stopErr
				}
				return nil
			}
			if fail {
				cancel()
				return release, startErr
			}
			return release, nil
		}}
	}
	stop, err := Start(ctx, step("a", false), step("b", true), step("c", false))
	if stop != nil || !errors.Is(err, startErr) || !errors.Is(err, stopErr) {
		t.Fatalf("rollback error: %v", err)
	}
	if !slices.Equal(log, []string{"start a", "start b", "stop b", "stop a"}) {
		t.Fatal(log)
	}
}

func TestValidateBeforeStartAndReleaseOnce(t *testing.T) {
	var starts, stops atomic.Int32
	step := Step{"test", func(context.Context) (Stop, error) {
		starts.Add(1)
		return func(context.Context) error { stops.Add(1); return nil }, nil
	}}
	for _, bad := range []Step{step, {}, {Name: "missing"}} {
		if _, err := Start(t.Context(), step, bad); err == nil {
			t.Fatal("invalid steps accepted")
		}
	}
	if starts.Load() != 0 {
		t.Fatal("started before validation")
	}
	release, err := Start(t.Context(), step)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := release(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if starts.Load() != 1 || stops.Load() != 1 {
		t.Fatal("unexpected lifecycle count")
	}
}

func TestCancellationBetweenSteps(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		ctx, cancel := context.WithCancel(t.Context())
		var stops int
		step := Step{"a", func(context.Context) (Stop, error) {
			cancel()
			return func(context.Context) error { stops++; return nil }, nil
		}}
		steps := []Step{step}
		if n == 0 {
			cancel()
		}
		if n == 2 {
			steps = append(steps, Step{"b", step.Start})
		}
		if _, err := Start(ctx, steps...); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if stops != min(n, 1) {
			t.Fatal(stops)
		}
		cancel()
	}
}
