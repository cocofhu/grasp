package database

import "testing"

func TestStrictSuperset(t *testing.T) {
	const original = "table a\ncolumn x\n"
	for _, tc := range []struct {
		actual snapshot
		want   bool
	}{
		{snapshot{"a": original, "b": "table b\n"}, true},
		{snapshot{"a": original}, false},
		{snapshot{"a": original + "index changed\n", "b": "table b\n"}, false},
		{snapshot{"c": "table c\n", "b": "table b\n"}, false},
	} {
		if strictSuperset(original, tc.actual) != tc.want {
			t.Errorf("unexpected compatibility for %q", tc.actual)
		}
	}
}
