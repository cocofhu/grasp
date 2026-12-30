package desktop

import (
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
	Chat    string    `json:"chat"`
	Expires time.Time `json:"expires"`
	Review  string    `json:"review,omitempty"`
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

// beginInput holds the kernel lock through the operation, even past its
// deadline. The reservation between actions can be revoked independently.
func (s *ControlStore) beginInput(chat string) (func(), error) {
	if chat == "" {
		if s.Read().Holder == HolderUser {
			return nil, errors.New(i18n.T(i18n.DesktopUserControl))
		}
		return func() {}, nil
	}
	var unlock func()
	err := s.update(func(f *controlFile) error {
		if s.effective(f.Clients).Holder == HolderUser {
			return errors.New(i18n.T(i18n.DesktopUserControl))
		}
		if owner := f.Input; owner != nil && owner.Expires.After(s.now()) {
			if owner.Chat != chat {
				return inputBusy()
			}
			if owner.Review != "" {
				return errors.New(i18n.T(i18n.DesktopReview))
			}
		}
		// Take the long lock inside the short metadata transaction so a
		// simultaneous takeover sees the correct in-flight owner.
		var err error
		unlock, err = s.lock(".input", syscall.LOCK_EX|syscall.LOCK_NB)
		if err != nil {
			return inputBusy()
		}
		f.Input = &inputOwner{Chat: chat, Expires: s.now().Add(chatInputTTL)}
		return nil
	})
	if err != nil {
		if unlock != nil {
			unlock()
		}
		return nil, err
	}
	return func() {
		defer unlock()
		_ = s.update(func(f *controlFile) error {
			// A late response cannot undo a release or a user handoff.
			if owner := f.Input; owner != nil && owner.Chat == chat && owner.Review == "" {
				owner.Expires = s.now().Add(chatInputTTL)
			}
			return nil
		})
	}, nil
}

// ReleaseChat is called before admitting the next turn and again by the
// supervisor when a worker exits. A viewer may still be using the desktop.
func ReleaseChat(id string) {
	key := sha256.Sum256([]byte(id))
	chat := hex.EncodeToString(key[:])
	s := NewControlStore(DefaultPaths(), nil)
	if owner := s.load().Input; owner == nil || owner.Chat != chat {
		return
	}
	_ = s.update(func(f *controlFile) error {
		if f.Input != nil && f.Input.Chat == chat {
			f.Input = nil
		}
		return nil
	})
}

// A screenshot started before a handoff, or while a viewer still has control,
// cannot acknowledge a later return of control.
func (s *ControlStore) observation(chat string) func() {
	f := s.load()
	owner := f.Input
	if owner == nil || owner.Chat != chat || owner.Review == "" || s.effective(f.Clients).Holder == HolderUser {
		return func() {}
	}
	return func() {
		_ = s.update(func(current *controlFile) error {
			if o := current.Input; o != nil && o.Chat == chat && o.Review == owner.Review && s.effective(current.Clients).Holder == HolderAgent {
				o.Review = ""
			}
			return nil
		})
	}
}
