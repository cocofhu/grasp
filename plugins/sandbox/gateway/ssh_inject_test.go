package gateway

import "testing"

func TestBundleStorePutWithTokenShared(t *testing.T) {
	s := testBundles(t, "fixture")
	set := s.publish(t, DefaultInjectBundleTTL, []byte("aaa"), []byte("bbb"))
	id1, id2 := set.Refs[0], set.Refs[1]
	if id1 == "" || id2 == "" || id1 == id2 {
		t.Fatalf("ids %q %q", id1, id2)
	}
	b1, err := s.Read(t.Context(), id1, set.Token)
	if err != nil || string(b1) != "aaa" {
		t.Fatalf("get1 %v %q", err, b1)
	}
	b2, err := s.Read(t.Context(), id2, set.Token)
	if err != nil || string(b2) != "bbb" {
		t.Fatalf("get2 %v %q", err, b2)
	}
}
