package store

import (
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestDeviceRedisIsolationAndExpiry(t *testing.T) {
	ctx := t.Context()
	cache := miniredis.RunT(t)
	open := func(tenant string) *Devices {
		s, err := OpenDevices(ctx, "redis://"+cache.Addr(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	a, b := open("first"), open("second")
	now := time.Now().UnixMilli()
	row := DeviceLogin{ID: "session", Owner: "alice", Provider: "github", Payload: "encrypted", NextPoll: now, ExpiresAt: now + 5000}
	if err := a.StartDevice(ctx, row, now, 5); err != nil {
		t.Fatal(err)
	}
	if err := b.CancelDevice(ctx, row.Owner, row.Provider, row.ID, now); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Device(ctx, row.Owner, row.Provider, row.ID); err != nil || got.ID != "" {
		t.Fatal("tenant overlap", err)
	}
	if got, err := a.Device(ctx, row.Owner, "codex", row.ID); err != nil || got.ID != "" {
		t.Fatal("provider overlap", err)
	}
	key := a.key(row.Owner, row.Provider)
	if ttl := cache.TTL(key); ttl != 5*time.Second {
		t.Fatal(ttl)
	}
	ok, err := a.ClaimDevice(ctx, row, now, now+10000, "lease")
	if err != nil || !ok {
		t.Fatal("claim", err)
	}
	cache.FastForward(6 * time.Second)
	if !cache.Exists(key) {
		t.Fatal("pruned active lease")
	}
	cache.FastForward(4 * time.Second)
	if cache.Exists(key) {
		t.Fatal("lease retained beyond TTL")
	}
}

func TestDeviceRedisUnavailable(t *testing.T) {
	ctx := t.Context()
	cache := miniredis.RunT(t)
	url := "redis://" + cache.Addr()
	if _, err := OpenDevices(ctx, url, ""); err == nil {
		t.Fatal("missing tenant accepted")
	}
	if _, err := OpenDevices(ctx, "redis://user:private-value@localhost:bad", "test"); err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatal("invalid URL must fail without disclosing credentials")
	}
	s, err := OpenDevices(ctx, url, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	row := DeviceLogin{ID: "session", Owner: "alice", Provider: "github", ExpiresAt: 5000}
	key := s.key(row.Owner, row.Provider)
	if err := cache.Set(key, "bad data"); err != nil {
		t.Fatal(err)
	}
	if err := s.StartDevice(ctx, row, 0, 5); err == nil {
		t.Fatal("overwrote malformed session data")
	}
	cache.Del(key)
	if err := s.StartDevice(ctx, row, 0, 5); err != nil {
		t.Fatal(err)
	}
	cache.SetError("LOADING Redis unavailable")
	if _, err := s.Device(ctx, row.Owner, row.Provider, row.ID); err == nil {
		t.Fatal("reported missing session on Redis failure")
	}
	if err := s.CancelDevice(ctx, row.Owner, row.Provider, row.ID, 0); err == nil {
		t.Fatal("reported successful cancellation on Redis failure")
	}
	cache.SetError("")
	if got, err := s.Device(ctx, row.Owner, row.Provider, row.ID); err != nil || got != row {
		t.Fatal("request lost on Redis failure", err)
	}
	cache.Close()
	if _, err := OpenDevices(ctx, url, "test"); err == nil {
		t.Fatal("accepted offline Redis")
	}
}
