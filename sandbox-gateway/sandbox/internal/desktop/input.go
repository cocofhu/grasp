package desktop

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"backend/internal/i18n"
)

// The launcher supplies the same key to one chat's desktop and browser
// tools. It is for coordination only. All chats run in the same guest.
const ChatEnv = "GRASP_DESKTOP_CHAT"

type inputOwner struct {
	Chat    string    `json:"chat"`
	Expires time.Time `json:"expires"`
}

// beginInput serializes mutations across the two stdio servers of every
// chat in this guest. flock lasts through the operation, including slow
// browser calls. The timestamp reserves the screen between consecutive
// actions and allows another chat to take over after inactivity or a crash.
func (s *ControlStore) beginInput(chat string) (func(), error) {
	if s.Read().Holder == HolderUser {
		return nil, errors.New(i18n.T(i18n.DesktopUserControl))
	}
	if chat == "" {
		return func() {}, nil
	}
	busy := errors.New(i18n.T(i18n.DesktopChatBusy))
	if os.MkdirAll(filepath.Dir(s.path), 0o755) != nil {
		return nil, busy
	}
	f, err := os.OpenFile(s.path+".input", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, busy
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, busy
	}
	var prior inputOwner
	if err := json.NewDecoder(io.LimitReader(f, 1024)).Decode(&prior); err != nil && !errors.Is(err, io.EOF) {
		// A process may have died in the middle of updating the timestamp.
		if info, statErr := f.Stat(); statErr != nil || info.ModTime().Add(ControlTTL).After(s.now()) {
			_ = f.Close()
			return nil, busy
		}
	}
	if prior.Chat != chat && prior.Expires.After(s.now()) {
		_ = f.Close()
		return nil, busy
	}
	renew := func() error {
		b, err := json.Marshal(inputOwner{Chat: chat, Expires: s.now().Add(ControlTTL)})
		if err != nil {
			return err
		}
		if _, err := f.WriteAt(b, 0); err != nil {
			return err
		}
		return f.Truncate(int64(len(b)))
	}
	if err := renew(); err != nil {
		_ = f.Close()
		return nil, busy
	}
	return func() {
		_ = renew()
		_ = f.Close()
	}, nil
}
