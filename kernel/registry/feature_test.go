package registry

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

func TestTypedFeatureRegistration(t *testing.T) {
	var log []string
	h := NewConfiguredHost(func(name string, dst any) error { *dst.(*string) = name; return nil })
	failure := errors.New("failed")
	build := func(env Env, in string) (string, error) {
		var name string
		if err := env.DecodeConfig(&name); err != nil {
			return "", err
		}
		env.OnStart(func(context.Context) (lifecycle.Stop, error) {
			log = append(log, "start "+name)
			var err error
			if name == "b" {
				err = failure
			}
			return func(context.Context) error { log = append(log, "stop "+name); return nil }, err
		})
		return in + name, nil
	}
	a, err := Register(h, "a", "", build)
	if err != nil || a != "a" {
		t.Fatalf("a: %q %v", a, err)
	}
	b, err := Register(h, "b", a, build)
	if err != nil || b != "ab" || len(log) > 0 {
		t.Fatalf("b: %q %v %v", b, err, log)
	}
	if err := h.Start(t.Context()); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := Register(h, "c", "", build); !errors.Is(err, ErrFrozen) {
		t.Fatal(err)
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(log, []string{"start a", "start b", "stop b", "stop a"}) {
		t.Fatal(log)
	}
}

func TestRegistrationErrorDiscardsOutputs(t *testing.T) {
	h := NewHost()
	out, err := Register(h, "broken", 0, func(env Env, _ int) (int, error) {
		if err := env.DecodeConfig(&struct{}{}); err != nil {
			t.Fatal(err)
		}
		return 42, errors.New("bad options")
	})
	if err == nil || out != 0 {
		t.Fatalf("result %d %v", out, err)
	}
	if err := h.Start(t.Context()); err == nil {
		t.Fatal("started a failed assembly")
	}
}
