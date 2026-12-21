//go:build linux || darwin || freebsd

package turnqueue

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/filestore"
)

func TestAbandonedClaimDiscovery(t *testing.T) {
	const childRoot = "GRASP_TEST_ABANDONED_CLAIM"
	if root := os.Getenv(childRoot); root != "" {
		store, err := filestore.New(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Claims().HoldClaim("orphan"); err != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	}
	dir := t.TempDir()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(dir, "turns.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(db) }()
	store := NewPendingStore(db)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestAbandonedClaimDiscovery$")
	cmd.Env = append(os.Environ(), childRoot+"="+filepath.Join(dir, "payloads"))
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("worker did not acquire the claim: %v %s", err, out)
	}
	lost := []byte(`{"Claim":"orphan"}`)
	held := []byte(`{"Claim":"live"}`)
	release, err := store.Claims().HoldClaim("live")
	if err != nil {
		t.Fatal(err)
	}
	defer release(true)
	for id, payload := range map[string][]byte{"owner": held, "lost": lost, "old": []byte("{}"), "waiting": lost} {
		if err := store.Save(id, []PendingTurn{{ID: id, Started: id != "waiting", Payload: payload}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(local string, want ...string) {
		t.Helper()
		got, err := store.AbandonedSessions(func(id string) bool { return id == local })
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v, err=%v", got, want, err)
		}
	}
	check("lost")
	check("", "lost")
	// One offline body must not hide another session's abandoned head
	// in the same discovery batch. Restore it before testing live locks.
	sum := fmt.Sprintf("%x", sha256.Sum256(held))
	file := filepath.Join(dir, "payloads", "sha256", sum[:2], sum)
	if err := os.Rename(file, file+".offline"); err != nil {
		t.Fatal(err)
	}
	found, readErr := store.AbandonedSessions(func(string) bool { return false })
	if readErr == nil || !slices.Equal(found, []string{"lost"}) {
		t.Fatalf("missing sibling head: got %v, err=%v", found, readErr)
	}
	if err := os.Rename(file+".offline", file); err != nil {
		t.Fatal(err)
	}
	check("", "lost")
	for _, tc := range []struct {
		payload []byte
		want    bool
	}{{held, false}, {lost, true}, {[]byte(`{"Claim":"missing"}`), true}, {[]byte("{}"), true}} {
		if got, err := store.CanRestoreAtStartup(tc.payload); err != nil || got != tc.want {
			t.Fatalf("startup eligibility for %s = %v, %v", tc.payload, got, err)
		}
	}
	store.RetireClaim(held)
	if unlock, err := store.Claims().HoldClaim("live"); err == nil {
		unlock(true)
		t.Fatal("live owner lost its marker")
	}
	store.RetireClaim(lost)
	check("")
	if store.Abandoned([]byte("{")) || store.Abandoned(lost) {
		t.Fatal("invalid claim authorized takeover")
	}
	var disabled *PendingStore
	if keys, err := disabled.AbandonedSessions(nil); err != nil || keys != nil || disabled.Abandoned(lost) {
		t.Fatal("disabled store reported abandoned work")
	}
	disabled.RetireClaim(lost)
}

func TestActivationReleasesClaimOnPersistenceRetry(t *testing.T) {
	h := newHarness()
	cfg := h.config()
	var attempts, released atomic.Int32
	cfg.HoldActive = func(*testItem) (func(bool), error) {
		if attempts.Add(1) == 1 {
			return nil, errors.New("temporary claim failure")
		}
		return func(bool) { released.Add(1) }, nil
	}
	cfg.Persist = func(_ *testItem, active bool, _ []*testItem) error {
		if active && attempts.Load() == 2 {
			return errors.New("temporary persistence failure")
		}
		return nil
	}
	q := New(cfg)
	if _, err := q.Enqueue(&testItem{id: "one"}, nil); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(t)
	if attempts.Load() != 3 || released.Load() != 2 || !slices.Equal(h.ran, []string{"one"}) {
		t.Fatalf("attempts=%d released=%d executions=%v", attempts.Load(), released.Load(), h.ran)
	}
}
