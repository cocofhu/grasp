package httpapi

import (
	"container/list"
	"sync"
	"time"
)

const (
	attemptWindow           = time.Minute
	attemptCapacity         = 4096
	attemptsPerIP           = 10
	attemptsPerAccountPerIP = 5
)

type attemptLimiter struct {
	mu             sync.Mutex
	byIP           attemptTable
	byIPAndAccount attemptTable
}

func (l *attemptLimiter) allow(ip, username string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	source := l.byIP.entry(attemptKey{ip: ip}, now)
	if source.count >= attemptsPerIP {
		return false
	}
	if username != "" {
		account := l.byIPAndAccount.entry(attemptKey{ip: ip, username: username}, now)
		if account.count >= attemptsPerAccountPerIP {
			return false
		}
		account.count++
	}
	source.count++
	return true
}

type attemptKey struct {
	ip       string
	username string
}

type attemptEntry struct {
	key   attemptKey
	start time.Time
	count int
}

type attemptTable struct {
	recent  list.List
	entries map[attemptKey]*list.Element
}

func (t *attemptTable) entry(key attemptKey, now time.Time) *attemptEntry {
	if element := t.entries[key]; element != nil {
		entry := element.Value.(*attemptEntry)
		if now.Sub(entry.start) >= attemptWindow {
			entry.start, entry.count = now, 0
		}
		t.recent.MoveToFront(element)
		return entry
	}
	if t.entries == nil {
		t.entries = make(map[attemptKey]*list.Element)
	}
	if len(t.entries) == attemptCapacity {
		oldest := t.recent.Back()
		delete(t.entries, oldest.Value.(*attemptEntry).key)
		t.recent.Remove(oldest)
	}
	entry := &attemptEntry{key: key, start: now}
	t.entries[key] = t.recent.PushFront(entry)
	return entry
}
