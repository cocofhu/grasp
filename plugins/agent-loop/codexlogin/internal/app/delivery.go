package app

import "sync"

// Each credential orders Broadcast and Forget independently. Hold a reference
// across the store operation, but take the delivery lock only after it returns:
// a store callback can itself revoke the login.
type loginDelivery struct {
	mu         sync.Mutex
	generation uint64
	users      int // protected by CodexLoginManager.mu
}

func (m *CodexLoginManager) holdDelivery(id string) (*loginDelivery, func()) {
	m.mu.Lock()
	d := m.deliveries[id]
	if d == nil {
		d = &loginDelivery{}
		m.deliveries[id] = d
	}
	d.users++
	m.mu.Unlock()
	return d, func() {
		m.mu.Lock()
		d.users--
		if d.users == 0 {
			delete(m.deliveries, id)
		}
		m.mu.Unlock()
	}
}

func (d *loginDelivery) snapshot() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.generation
}
