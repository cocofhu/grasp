package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// ledgerSessions bounds how many native sessions a ledger remembers.
const ledgerSessions = 256

// UsageLedger keeps, per native session, the baselines that turn a CLI's
// running session counters into per-turn usage. It belongs to the Provider,
// not to one engine: a session resumed in a replacement process continues the
// CLI's counters, so its first turn there is differenced against the last
// turn of the process it replaced. With a state directory the baselines are
// also saved there, for a session a restarted backend resumes.
type UsageLedger[T any] struct {
	mu       sync.Mutex // guards order and sessions, never file I/O
	order    []ledgerKey
	sessions map[ledgerKey]*ledgerEntry[T]
}

type ledgerKey struct{ dir, session string }

// ledgerEntry holds one session's baseline. Its mutex orders the session's
// reports together with their file reads and writes, so a slow state
// directory delays that session only.
type ledgerEntry[T any] struct {
	users int // holders and waiters, guarded by UsageLedger.mu; never evicted while positive
	mu    sync.Mutex
	b     *T // loaded on first use
}

// Lock returns the session's baseline, loaded from dir on first use, with
// the session locked until unlock. Entries beyond ledgerSessions are evicted
// oldest first, skipping ones in use: two entries for one session would each
// save their own baseline over the other's.
func (l *UsageLedger[T]) Lock(dir, session string) (b *T, unlock func()) {
	key := ledgerKey{dir, session}
	l.mu.Lock()
	e, ok := l.sessions[key]
	if !ok {
		if l.sessions == nil {
			l.sessions = map[ledgerKey]*ledgerEntry[T]{}
		}
		if len(l.order) >= ledgerSessions {
			l.evictIdleLocked()
		}
		e = &ledgerEntry[T]{}
		l.sessions[key] = e
		l.order = append(l.order, key)
	}
	e.users++
	l.mu.Unlock()
	e.mu.Lock()
	if e.b == nil {
		e.b = loadBaseline[T](dir, session)
	}
	return e.b, func() {
		e.mu.Unlock()
		l.mu.Lock()
		e.users--
		l.mu.Unlock()
	}
}

// evictIdleLocked drops the oldest entry not in use; its baseline is on disk.
func (l *UsageLedger[T]) evictIdleLocked() {
	for i, session := range l.order {
		if l.sessions[session].users == 0 {
			delete(l.sessions, session)
			l.order = slices.Delete(l.order, i, i+1)
			return
		}
	}
}

// baselinePath names the session's file under dir; session ids are hashed so
// any id is a safe file name.
func baselinePath(dir, session string) string {
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(dir, "usage", hex.EncodeToString(sum[:16])+".json")
}

func loadBaseline[T any](dir, session string) *T {
	b := new(T)
	if dir == "" {
		return b
	}
	raw, err := os.ReadFile(baselinePath(dir, session))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("provider: reading the usage baseline failed: %v", err)
		}
		return b
	}
	if err := json.Unmarshal(raw, b); err != nil {
		log.Printf("provider: cannot parse the usage baseline, ignoring it: %v", err)
		return new(T)
	}
	return b
}

// SaveUsageBaseline writes the session's baseline atomically and keeps only the
// newest ledgerSessions files.
func SaveUsageBaseline[T any](dir, session string, b *T) bool {
	if dir == "" {
		return true
	}
	if err := writeBaseline(baselinePath(dir, session), b); err != nil {
		log.Printf("provider: saving the usage baseline failed: %v", err)
		return false
	}
	pruneBaselines(filepath.Join(dir, "usage"))
	return true
}

func writeBaseline[T any](path string, b *T) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, raw)
}

func pruneBaselines(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= ledgerSessions {
		return
	}
	type file struct {
		name string
		mod  time.Time
	}
	files := make([]file, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && filepath.Ext(e.Name()) == ".json" {
			files = append(files, file{e.Name(), info.ModTime()})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return a.mod.Compare(b.mod) })
	for _, f := range files[:max(len(files)-ledgerSessions, 0)] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}
