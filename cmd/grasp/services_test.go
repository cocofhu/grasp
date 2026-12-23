package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/kernel/lifecycle"
)

func TestMaintenanceWaitsForTurnsAndSuccessfulArchive(t *testing.T) {
	turns, attempts := 1, 0
	archiveFailure := errors.New("archive failed")
	var archiveErr error
	maintenance := maintenanceHandler(lifecycle.NewCoordinator(time.Second), func() int { return turns }, func(context.Context) error {
		attempts++
		return archiveErr
	}, func(context.Context) error { return archiveErr })
	check := func(begin, draining, safe, wantErr bool, wantAttempts int) {
		t.Helper()
		state, err := maintenance(t.Context(), begin)
		if (err != nil) != wantErr || (begin && archiveErr != nil && !errors.Is(err, archiveErr)) {
			t.Fatalf("begin=%v, turns=%d: %v", begin, turns, err)
		}
		if state["draining"] != draining || state["conversationTurns"] != turns || state["safeToStop"] != safe || attempts != wantAttempts {
			t.Fatalf("begin=%v, turns=%d: state=%v attempts=%d", begin, turns, state, attempts)
		}
	}
	check(false, false, false, false, 0)
	check(true, true, false, true, 0)
	turns = 0
	check(false, true, false, false, 0)
	check(true, true, true, false, 1)
	check(false, true, true, false, 1)

	// A failed repeat request invalidates the earlier success, including on polls.
	archiveErr = archiveFailure
	check(true, true, false, true, 2)
	check(false, true, false, false, 2)
	archiveErr = nil
	check(true, true, true, false, 3)
	archiveErr = archiveFailure
	check(false, true, false, false, 3)
	archiveErr = nil
	check(false, true, false, false, 3)
	check(true, true, true, false, 4)
}
