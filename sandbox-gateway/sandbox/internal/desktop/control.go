package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Holder values.
const (
	HolderAgent = "agent"
	HolderUser  = "user"
)

// ControlTTL is how long one user renewal lasts; viewers renew every 10s.
const ControlTTL = 30 * time.Second

// ErrBadHolder rejects any holder other than agent or user.
var ErrBadHolder = errors.New("holder must be agent or user")

// Control is the effective control state.
type Control struct {
	Holder    string
	ExpiresAt time.Time
}

// The viewer leases and the chat to resume are committed together.
type controlFile struct {
	Turns   map[string]*browserTurn `json:"turns,omitempty"`
	Input   *inputOwner             `json:"input,omitempty"`
	Clients map[string]time.Time    `json:"clients"`
}

// ControlStore reads and writes RunDir/control. Any unexpired viewer makes
// the holder user; with none left the agent holds control.
type ControlStore struct {
	path string
	now  func() time.Time
}

// NewControlStore uses p.RunDir/control.
func NewControlStore(p Paths, now func() time.Time) *ControlStore {
	if now == nil {
		now = time.Now
	}
	return &ControlStore{path: p.controlPath(), now: now}
}

func (s *ControlStore) load() controlFile {
	b, err := os.ReadFile(s.path)
	var f controlFile
	if err != nil || json.Unmarshal(b, &f) != nil || f.Clients == nil {
		return controlFile{Clients: map[string]time.Time{}}
	}
	return f
}

func (s *ControlStore) effective(clients map[string]time.Time) Control {
	now := s.now()
	var latest time.Time
	for id, exp := range clients {
		if !exp.After(now) {
			delete(clients, id)
			continue
		}
		if exp.After(latest) {
			latest = exp
		}
	}
	if latest.IsZero() {
		return Control{Holder: HolderAgent}
	}
	return Control{Holder: HolderUser, ExpiresAt: latest}
}

// Read returns the effective state. An unreadable file means agent control.
func (s *ControlStore) Read() Control {
	return s.effective(s.load().Clients)
}

// Set takes (user) or returns (agent) control for one viewer. An empty
// client id is the shared "default" viewer.
func (s *ControlStore) Set(holder, client string) (Control, error) {
	holder = strings.TrimSpace(holder)
	if holder != HolderAgent && holder != HolderUser {
		return Control{}, ErrBadHolder
	}
	client = strings.TrimSpace(client)
	if client == "" {
		client = "default"
	}
	if len(client) > 128 {
		client = client[:128]
	}
	var ctl Control
	err := s.update(func(f *controlFile) error {
		wasHeld := s.effective(f.Clients).Holder == HolderUser
		now := s.now()
		if holder == HolderUser {
			f.Clients[client] = now.Add(ControlTTL)
		} else {
			delete(f.Clients, client)
		}
		ctl = s.effective(f.Clients)
		if owner := f.Input; owner != nil && (wasHeld || ctl.Holder == HolderUser) {
			// Start the fresh interval at handback, or at the last
			// viewer's expiry if the connection drops without handback.
			if !wasHeld && !owner.Expires.After(now) && !s.inputRunning() {
				f.Input = nil
			} else {
				owner.Review = rand.Text()
				owner.Reviewed = nil
				returned := now
				if ctl.Holder == HolderUser {
					returned = ctl.ExpiresAt
				}
				owner.Expires = returned.Add(chatInputTTL)
			}
		}
		return nil
	})
	return ctl, err
}

func (s *ControlStore) inputRunning() bool {
	unlock, err := s.lock(".input", syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		unlock()
	}
	return errors.Is(err, syscall.EWOULDBLOCK)
}

// Callers can validate a snapshot or acquire a kernel lock under the guard
// without rewriting the control file.
var errControlUnchanged = errors.New("unchanged control state")

func (s *ControlStore) update(change func(*controlFile) error) error {
	unlock, err := s.lock(".guard", syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer unlock()
	current := s.load()
	if err := change(&current); err != nil {
		if err == errControlUnchanged {
			return nil
		}
		return err
	}
	b, err := json.Marshal(current)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".control-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		return errors.Join(werr, cerr)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
