package registry

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

type fixture struct {
	name     string
	register func(*Host) error
}

func (f fixture) Name() string           { return f.name }
func (f fixture) Register(h *Host) error { return f.register(h) }

func TestSlotsCarryOneProviderEach(t *testing.T) {
	greeting := NewSlot[func() string]("greeting")
	count := NewSlot[int]("count")
	h, err := Load(fixture{name: "hello", register: func(h *Host) error {
		return greeting.Provide(h, func() string { return "hello" })
	}})
	if err != nil {
		t.Fatal(err)
	}
	if fn, ok := greeting.Get(h); !ok || fn() != "hello" {
		t.Fatalf("greeting provided = %v", ok)
	}
	if _, ok := count.Get(h); ok {
		t.Fatal("an unprovided slot must be absent")
	}
	if _, ok := greeting.Get(nil); ok {
		t.Fatal("a nil host has no contributions")
	}

	_, err = Load(
		fixture{name: "first", register: func(h *Host) error { return count.Provide(h, 1) }},
		fixture{name: "second", register: func(h *Host) error { return count.Provide(h, 2) }},
	)
	if err == nil || !strings.Contains(err.Error(), "slot count is already provided by first") {
		t.Fatalf("second provider error = %v", err)
	}
}

func TestLoadRejectsDuplicateNamesAndRegistrationErrors(t *testing.T) {
	ok := func(*Host) error { return nil }
	if _, err := Load(fixture{"same", ok}, fixture{"same", ok}); err == nil {
		t.Fatal("duplicate plugin names must fail")
	}
	if _, err := Load(fixture{"", ok}); err == nil {
		t.Fatal("an empty plugin name must fail")
	}
	broken := errors.New("broken")
	if _, err := Load(fixture{"bad", func(*Host) error { return broken }}); !errors.Is(err, broken) {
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
	h, err := Load(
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

func TestCoreProvidesSlotsBeforePluginsLoad(t *testing.T) {
	store := NewSlot[string]("store")
	h := NewHost()
	if err := store.Provide(h, "core store"); err != nil {
		t.Fatal(err)
	}
	var seen string
	err := h.Load(fixture{"reader", func(h *Host) error {
		seen, _ = store.Get(h)
		return nil
	}})
	if err != nil || seen != "core store" {
		t.Fatalf("plugin saw %q, %v", seen, err)
	}
	err = h.Load(fixture{"thief", func(h *Host) error { return store.Provide(h, "other") }})
	if err == nil || !strings.Contains(err.Error(), "slot store is already provided by the core") {
		t.Fatalf("overriding a core slot = %v", err)
	}
}

func TestRollbackOnlyStartedFeatures(t *testing.T) {
	var stopped []string
	slot := NewSlot[string]("test")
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
	h, err := Load(add("first", nil), add("failed", failure), add("last", nil))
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
	if h.Start(t.Context()) == nil || h.Load(add("late", nil)) == nil || slot.Provide(h, "late") == nil {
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
