//go:build linux || darwin || freebsd

package local

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPreparationSharedUntilLastAttemptExits(t *testing.T) {
	dir := t.TempDir()
	first, peer := &store{root: dir}, &store{root: dir}
	const key = "session/request"
	hold := func(s *store) func() {
		t.Helper()
		release, err := s.HoldPreparation(key)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	assertBusy := func(want bool) {
		t.Helper()
		if busy, err := peer.Preparing(key); err != nil || busy != want {
			t.Fatalf("preparing=%t, want %t, err=%v", busy, want, err)
		}
	}
	assertBusy(false)
	release := hold(first)
	retry := hold(peer)
	assertBusy(true)
	release()
	assertBusy(true)
	if busy, err := peer.Preparing("another"); err != nil || busy {
		t.Fatalf("unrelated reservation: %t %v", busy, err)
	}
	retry()
	assertBusy(false)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				finish, err := peer.HoldPreparation(key)
				if err != nil {
					t.Error(err)
					return
				}
				if busy, err := first.Preparing(key); err != nil || !busy {
					t.Errorf("in-flight attempt not observable: %v", err)
				}
				finish()
			}
		})
	}
	wg.Wait()
	if entries, err := os.ReadDir(filepath.Join(dir, "preparations")); err != nil || len(entries) != 0 {
		t.Fatalf("markers left after retries: %v %v", entries, err)
	}
}

func TestPreparationSweepKeepsLiveAttempts(t *testing.T) {
	dir := t.TempDir()
	first, peer := &store{root: dir}, &store{root: dir}
	release, err := first.HoldPreparation("live")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	path := first.preparationPath("crashed")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	stale, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stale.Close() }()
	if busy, err := peer.Preparing("live"); err != nil || !busy {
		t.Fatal("active attempt lost during sweep", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("crash marker was not swept", err)
	}
	retry, err := peer.HoldPreparation("crashed")
	if err != nil {
		t.Fatal(err)
	}
	defer retry()
	if busy, err := retirePreparation(stale, path); err != nil || !busy {
		t.Fatal("a stale probe claimed absence", err)
	}
	if busy, err := first.Preparing("crashed"); err != nil || !busy {
		t.Fatal("a stale probe lost the replacement lock", err)
	}
}
