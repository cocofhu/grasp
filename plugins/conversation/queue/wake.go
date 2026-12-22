package turnqueue

// Wakeups is a lossy, nonblocking hint. The next read checks durable state
// even when every publication was missed or arrived out of order.
type Wakeups interface {
	Notify(session string)
	Watch(session string) (<-chan struct{}, func())
}

func (p *PendingStore) WithWakeups(w Wakeups) *PendingStore {
	return &PendingStore{db: p.db, edits: p.edits, onDiscard: p.onDiscard, wake: w}
}

func (p *PendingStore) Watch(session string) (<-chan struct{}, func()) {
	if p == nil || p.wake == nil {
		return nil, func() {}
	}
	return p.wake.Watch(session)
}
