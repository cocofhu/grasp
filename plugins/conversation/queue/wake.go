package turnqueue

import (
	"context"
	"iter"
	"time"
)

// Wakeups is a lossy, nonblocking hint. The next read checks durable state
// even when every publication was missed or arrived out of order.
type Wakeups interface {
	Notify(session string)
	NotifyPeers(key string)
	Watch(session string) (<-chan struct{}, func())
}

func (p *PendingStore) WithWakeups(w Wakeups) *PendingStore {
	writer := p.writer()
	writer.wake = w
	return writer
}

// Notify wakes observers after a caller-owned transaction commits.
func (p *PendingStore) Notify(session string) {
	if p != nil && p.wake != nil {
		p.wake.Notify(session)
	}
}

// NotifyPeers excludes this node when the caller already published locally.
func (p *PendingStore) NotifyPeers(key string) {
	if p != nil && p.wake != nil {
		p.wake.NotifyPeers(key)
	}
}

func (p *PendingStore) Watch(session string) (<-chan struct{}, func()) {
	if p == nil || p.wake == nil {
		return nil, func() {}
	}
	return p.wake.Watch(session)
}

// Poll coalesces notification bursts and bounds read frequency. It also wakes
// once a second without a hint, so a disconnected subscriber can always catch up.
// The yielded value reports whether a notification triggered this read.
func (p *PendingStore) Poll(ctx context.Context, session string) iter.Seq[bool] {
	return func(yield func(bool) bool) {
		hints, release := p.Watch(session)
		defer release()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			hinted := false
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case _, ok := <-hints:
				if !ok {
					hints = nil
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
				hinted = true
			}
			if !yield(hinted) {
				return
			}
		}
	}
}
