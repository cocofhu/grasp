package desktop

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"backend/internal/i18n"
)

// The launcher supplies the same opaque key to one chat's desktop and browser
// tools. It is for coordination only. All chats run in the same guest.
const ChatEnv = "GRASP_DESKTOP_CHAT"

const chatInputTTL = 5 * time.Minute

type inputOwner struct {
	Chat     string          `json:"chat"`
	Expires  time.Time       `json:"expires"`
	Review   string          `json:"review,omitempty"`
	Reviewed map[string]bool `json:"reviewed,omitempty"`
}

// Keep the lock inode separate from the atomically replaced control file.
// Only the short read/modify/write section waits. A competing tool fails fast.
func (s *ControlStore) lock(suffix string, flags int) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.path+suffix, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), flags); err != nil {
		_ = f.Close()
		return nil, err
	}
	if strings.HasPrefix(suffix, ".tab-") {
		// A concurrent opener could have acquired the previous, already
		// unlinked inode. Do not let it run alongside a fresh owner.
		held, err := f.Stat()
		current, statErr := os.Lstat(f.Name())
		if err != nil || statErr != nil || !os.SameFile(held, current) {
			_ = f.Close()
			return nil, syscall.EWOULDBLOCK
		}
		return func() {
			_ = os.Remove(f.Name())
			_ = f.Close()
		}, nil
	}
	return func() { _ = f.Close() }, nil
}

func inputBusy() error {
	return errors.New(i18n.T(i18n.DesktopChatBusy, int(chatInputTTL/time.Minute)))
}

// Keep only live turns. A lookup may outlive its turn even if the worker
// and the Chrome MCP connection are reused by the next prompt.
type browserTurn struct {
	Key  string               `json:"key"`
	Tabs map[string]time.Time `json:"tabs,omitempty"`
}

func (s *ControlStore) browserTurn(chat string) (string, error) {
	var key string
	err := s.update(func(f *controlFile) error {
		if f.Turns == nil {
			f.Turns = make(map[string]*browserTurn)
		}
		if t := f.Turns[chat]; t != nil {
			key = t.Key
			return errControlUnchanged
		}
		key = rand.Text()
		f.Turns[chat] = &browserTurn{Key: key}
		return nil
	})
	return key, err
}

type desktopAction struct {
	chat, turn, tab          string
	front, mayFocus, observe bool
}

func (s *ControlStore) beginInput(chat string) (func(), error) {
	if chat == "" {
		if s.Read().Holder == HolderUser {
			return nil, errors.New(i18n.T(i18n.DesktopUserControl))
		}
		return func() {}, nil
	}
	return s.beginAction(desktopAction{chat: chat, front: true})
}

// Acquire the long lock inside the metadata transaction. Background actions
// that can open a window may overlap each other, but never a foreground tool.
func (s *ControlStore) beginAction(a desktopAction) (func(), error) {
	var unlock func()
	var review string
	err := s.update(func(f *controlFile) error {
		if s.effective(f.Clients).Holder == HolderUser {
			return errors.New(i18n.T(i18n.DesktopUserControl))
		}
		now := s.now()
		if a.turn != "" {
			if err := a.checkTurn(f, now); err != nil {
				return err
			}
		}
		if !a.front && !a.mayFocus {
			return errControlUnchanged
		}
		owner := f.Input
		if owner != nil && owner.Expires.After(now) {
			if owner.Chat != a.chat {
				return inputBusy()
			}
			if owner.Review != "" && !a.observe && !owner.Reviewed[a.tab] {
				return errors.New(i18n.T(i18n.DesktopReview))
			}
		} else {
			owner = &inputOwner{Chat: a.chat}
		}
		mode := syscall.LOCK_SH
		if a.front {
			mode = syscall.LOCK_EX
		}
		var err error
		unlock, err = s.lock(".input", mode|syscall.LOCK_NB)
		if err != nil {
			return inputBusy()
		}
		if a.front {
			review = owner.Review
			owner.Expires = now.Add(chatInputTTL)
			f.Input = owner
		} else if a.turn == "" {
			return errControlUnchanged
		}
		return nil
	})
	if err != nil {
		if unlock != nil {
			unlock()
		}
		return nil, err
	}
	return func() {
		if unlock != nil {
			defer unlock()
		}
		if !a.front && (a.turn == "" || !a.mayFocus) {
			return
		}
		_ = s.update(func(f *controlFile) error {
			// A late response cannot undo a release or a user handoff.
			expires := s.now().Add(chatInputTTL)
			if owner := f.Input; a.front && owner != nil && owner.Chat == a.chat && owner.Review == review {
				owner.Expires = expires
			}
			if t := f.Turns[a.chat]; t != nil && t.Key == a.turn {
				t.reserve(a.tab, expires)
			}
			return nil
		})
	}, nil
}

// A pre-existing page is reserved from the first mutation or foreground
// selection until the end of the turn or five minutes of inactivity.
func (a desktopAction) checkTurn(f *controlFile, now time.Time) error {
	t := f.Turns[a.chat]
	if t == nil || t.Key != a.turn {
		return errors.New(i18n.T(i18n.DesktopTurnEnded))
	}
	for chat, other := range f.Turns {
		if chat != a.chat && other.Tabs[a.tab].After(now) {
			return errors.New(i18n.T(i18n.DesktopTabBusy))
		}
	}
	if a.mayFocus || a.front {
		for tab, until := range t.Tabs {
			if !until.After(now) {
				delete(t.Tabs, tab)
			}
		}
		t.reserve(a.tab, now.Add(chatInputTTL))
	}
	return nil
}

func (t *browserTurn) reserve(tab string, until time.Time) {
	if t.Tabs == nil {
		t.Tabs = make(map[string]time.Time)
	}
	t.Tabs[tab] = until
}

// ReleaseChat is called before admitting the next turn and again by the
// supervisor when a worker exits. A viewer may still be using the desktop.
func ReleaseChat(id string) {
	key := sha256.Sum256([]byte(id))
	chat := hex.EncodeToString(key[:])
	s := NewControlStore(DefaultPaths(), nil)
	if _, err := os.Stat(filepath.Dir(s.path)); os.IsNotExist(err) {
		return
	}
	_ = s.update(func(f *controlFile) error {
		if f.Turns[chat] == nil && (f.Input == nil || f.Input.Chat != chat) {
			return errControlUnchanged
		}
		delete(f.Turns, chat)
		if f.Input != nil && f.Input.Chat == chat {
			f.Input = nil
		}
		return nil
	})
}

// A screenshot started before a handoff, or while a viewer still has control,
// cannot acknowledge a later return of control. The empty target denotes
// the desktop. A browser snapshot only acknowledges its actual Chrome tab.
func (s *ControlStore) observation(chat, tab string) func() {
	f := s.load()
	owner := f.Input
	if owner == nil || owner.Chat != chat || owner.Review == "" || s.effective(f.Clients).Holder == HolderUser {
		return func() {}
	}
	return func() {
		_ = s.update(func(current *controlFile) error {
			o := current.Input
			if o == nil || o.Chat != chat || o.Review != owner.Review || s.effective(current.Clients).Holder != HolderAgent {
				return errControlUnchanged
			}
			if o.Reviewed == nil {
				o.Reviewed = make(map[string]bool)
			}
			o.Reviewed[tab] = true
			return nil
		})
	}
}
