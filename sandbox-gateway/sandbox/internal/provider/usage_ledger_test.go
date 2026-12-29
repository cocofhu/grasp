package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSessionLedgerForgetsTheOldestSessions(t *testing.T) {
	var l UsageLedger[int]
	for i := range ledgerSessions + 1 {
		_, unlock := l.Lock("", strconv.Itoa(i))
		unlock()
	}
	if _, kept := l.sessions[ledgerKey{session: "0"}]; kept || len(l.sessions) != ledgerSessions {
		t.Fatalf("kept %d sessions, oldest kept=%v", len(l.sessions), kept)
	}
}

func TestSavedBaselinesAreBounded(t *testing.T) {
	state := t.TempDir()
	var l UsageLedger[int]
	for i := range ledgerSessions + 3 {
		v, unlock := l.Lock(state, strconv.Itoa(i))
		*v = i
		SaveUsageBaseline(state, strconv.Itoa(i), v)
		unlock()
	}
	entries, err := os.ReadDir(filepath.Join(state, "usage"))
	if err != nil || len(entries) != ledgerSessions {
		t.Fatalf("saved %d baselines (%v), want %d", len(entries), err, ledgerSessions)
	}
}

func TestUnreadableBaselineStartsOver(t *testing.T) {
	state := t.TempDir()
	path := baselinePath(state, "s")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var l UsageLedger[int]
	v, unlock := l.Lock(state, "s")
	defer unlock()
	if *v != 0 {
		t.Fatalf("retained corrupt baseline: %d", *v)
	}
}

func TestALedgerEntryInUseIsNotEvicted(t *testing.T) {
	l := &UsageLedger[int]{}
	held, unlock := l.Lock("", "held")
	for i := range ledgerSessions {
		_, u := l.Lock("", fmt.Sprintf("s%d", i))
		u()
	}
	unlock()
	again, unlock := l.Lock("", "held")
	defer unlock()
	if again != held {
		t.Fatal("an entry in use was evicted; its session now has two baselines")
	}
	if len(l.sessions) > ledgerSessions+1 {
		t.Fatalf("ledger grew to %d entries", len(l.sessions))
	}
}
