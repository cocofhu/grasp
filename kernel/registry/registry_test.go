package registry

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestOrderedOwnershipAndFreeze(t *testing.T) {
	type name string
	var r Table[name, int]
	if _, ok := r.Lookup("absent"); ok {
		t.Fatal("unexpected binding")
	}
	if err := r.Add("a", "z", 7); err != nil {
		t.Fatal(err)
	}
	if err := r.Add("b", "z", 8); err == nil || !strings.Contains(err.Error(), "a and b") {
		t.Fatalf("duplicate error = %v", err)
	}
	if r.Add("", "k", 3) == nil || r.Add("a", " ", 3) == nil {
		t.Fatal("missing owner or key accepted")
	}
	if err := r.Add("a", "a", 9); err != nil {
		t.Fatal(err)
	}
	r.Freeze()
	r.Keys()[0] = "changed"
	if got := r.Keys(); !slices.Equal(got, []name{"z", "a"}) {
		t.Fatal(got)
	}
	if val, ok := r.Lookup("z"); !ok || val != 7 {
		t.Fatal(val, ok)
	}
	if !errors.Is(r.Add("b", "new", 1), ErrFrozen) {
		t.Fatal("registration allowed after freeze")
	}
}

func TestIsNil(t *testing.T) {
	var hidden interface{ String() string } = (*strings.Builder)(nil)
	for _, value := range []any{nil, hidden, (func())(nil), []byte(nil), map[string]int(nil), (chan int)(nil)} {
		if !IsNil(value) {
			t.Errorf("accepted nil %T", value)
		}
	}
	for _, value := range []any{new(strings.Builder), func() {}, []byte{}, map[string]int{}, make(chan int), 0, false, "", struct{}{}} {
		if IsNil(value) {
			t.Errorf("rejected non-nil %T", value)
		}
	}
}
