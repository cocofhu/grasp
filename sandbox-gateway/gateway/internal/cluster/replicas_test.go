package cluster

import (
	"crypto/rand"
	"testing"
)

func TestReplicaOrigins(t *testing.T) {
	const a = "a=https://gateway-a:8090"
	for _, spec := range []string{"", "b=https://b", "a", "a=http://example.com", "a=https://x@y", "a=https://x/", "a=https://x?", "a=https://x#frag", "a=https://x:0", "a=https://x:99999", "a=https://*", a + "," + a, a + ",b=https://gateway-a:8090", a + ",bad.id=https://b"} {
		if (&Routes{}).ConfigureReplicas("a", spec) == nil {
			t.Errorf("accepted %q", spec)
		}
	}
	if (&Routes{}).ConfigureReplicas("", a) == nil {
		t.Fatal("unnamed peer")
	}
	if err := (&Routes{}).ConfigureReplicas("", ""); err != nil {
		t.Fatal(err)
	}
}

func TestReplicaLookup(t *testing.T) {
	ctx := t.Context()
	id := rand.Text()
	a, b, restarted := testRoutes(t, id), testRoutes(t, id), testRoutes(t, id)
	for r, name := range map[*Routes]string{a: "a", b: "b", restarted: "a"} {
		if err := r.ConfigureReplicas(name, "a=https://gw-a:8090,b=https://gw-b:8090"); err != nil {
			t.Fatal(err)
		}
	}
	lease := claimRunner(t, a, "p", "launch")
	for r, want := range map[*Routes]string{a: "", b: "https://gw-a:8090"} {
		got, ok := r.Lookup(ctx, "p", "unit-7", "launch")
		if !ok || got.Origin != want || got.Owner != lease.record.Owner || got.Connection != lease.Connection() {
			t.Fatal("wrong route", got)
		}
	}
	if _, ok := restarted.Lookup(ctx, "p", "unit-7", "launch"); ok {
		t.Fatal("routed back to a restarted process")
	}
	if _, ok := b.Lookup(ctx, "p", "unit-7", "stale"); ok {
		t.Fatal("launch mismatch")
	}
	for _, field := range []*string{&lease.record.Pool, &lease.record.Instance, &lease.record.Binding, &lease.record.Owner, &lease.record.Connection} {
		prev := *field
		*field = ""
		if err := a.cache.Set(ctx, a.key("p", "unit-7"), lease.value(), a.ttl).Err(); err != nil {
			t.Fatal(err)
		}
		*field = prev
		if _, ok := b.Lookup(ctx, "p", "unit-7", "launch"); ok {
			t.Fatal("incomplete record")
		}
	}
	for _, owner := range []string{"https://other", "c." + rand.Text(), "a.https://other"} {
		lease.record.Owner = owner
		if err := a.cache.Set(ctx, lease.key(), lease.value(), a.ttl).Err(); err != nil {
			t.Fatal(err)
		}
		if _, ok := b.Lookup(ctx, "p", "unit-7", "launch"); ok {
			t.Fatal("untrusted destination")
		}
	}
}
