// Package registry collects typed contributions during single-threaded assembly.
// Each extension point owns its table and publishes it only after Freeze.
package registry

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

var ErrFrozen = errors.New("registration is closed")

// IsNil checks a required binding during assembly, including a typed nil
// stored in an interface. Zero values and empty collections remain valid.
func IsNil(value any) bool {
	v := reflect.ValueOf(value)
	nilable := []reflect.Kind{reflect.Pointer, reflect.Func, reflect.Slice, reflect.Map, reflect.Chan, reflect.UnsafePointer}
	return !v.IsValid() || (slices.Contains(nilable, v.Kind()) && v.IsNil())
}

type entry[V any] struct {
	owner string
	value V
}

// Table retains contribution order. Its zero value is ready for assembly.
// Concurrent lookups are supported after Freeze. A contribution's owner
// remains responsible for the thread safety of its value.
type Table[K ~string, V any] struct {
	keys    []K
	entries map[K]entry[V]
	frozen  bool
}

// Add rejects ambiguous ownership instead of silently replacing a binding.
func (t *Table[K, V]) Add(owner string, key K, value V) error {
	if t.frozen {
		return ErrFrozen
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(string(key)) == "" {
		return errors.New("registration requires an owner and a key")
	}
	if prev, ok := t.entries[key]; ok {
		return fmt.Errorf("duplicate %q from %s and %s", key, prev.owner, owner)
	}
	if t.entries == nil {
		t.entries = make(map[K]entry[V])
	}
	t.entries[key] = entry[V]{owner, value}
	t.keys = append(t.keys, key)
	return nil
}

func (t *Table[K, V]) Freeze() { t.frozen = true }

func (t *Table[K, V]) Lookup(key K) (V, bool) {
	x, ok := t.entries[key]
	return x.value, ok
}

func (t *Table[K, V]) Keys() []K { return slices.Clone(t.keys) }
