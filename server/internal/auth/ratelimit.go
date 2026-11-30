package auth

import (
	"container/list"
	"sync"
	"time"
)

const (
	attemptWindow   = time.Minute
	attemptCapacity = 4096
	attemptsPerIP   = 10
	attemptsPerUser = 30
)

type attemptLimiter struct {
	mu      sync.Mutex
	ip      attemptTable
	account attemptTable
}

func (l *attemptLimiter) allow(ip, username string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.ip.allow(ip, now, attemptsPerIP) {
		return false
	}
	return username == "" || l.account.allow(username, now, attemptsPerUser)
}

type attemptEntry struct {
	key   string
	start time.Time
	count int
}

type attemptTable struct {
	recent  list.List
	entries map[string]*list.Element
}

func (t *attemptTable) allow(key string, now time.Time, limit int) bool {
	if element := t.entries[key]; element != nil {
		entry := element.Value.(*attemptEntry)
		if now.Sub(entry.start) >= attemptWindow {
			entry.start, entry.count = now, 0
		}
		t.recent.MoveToFront(element)
		if entry.count >= limit {
			return false
		}
		entry.count++
		return true
	}
	if t.entries == nil {
		t.entries = make(map[string]*list.Element)
	}
	if len(t.entries) == attemptCapacity {
		oldest := t.recent.Back()
		delete(t.entries, oldest.Value.(*attemptEntry).key)
		t.recent.Remove(oldest)
	}
	t.entries[key] = t.recent.PushFront(&attemptEntry{key: key, start: now, count: 1})
	return true
}
