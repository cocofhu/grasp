package keys

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/sshkey"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const maxSSHKeysPerUser = 20

var (
	ErrSSHKeyLimit    = apperr.New(http.StatusBadRequest, identitycodes.SSHKeyLimit, fmt.Sprintf("an account can register at most %d public keys", maxSSHKeysPerUser), map[string]any{"max": maxSSHKeysPerUser})
	ErrSSHKeyExists   = apperr.New(http.StatusConflict, identitycodes.SSHKeyExists, "this public key is already registered", nil)
	ErrSSHKeyNotFound = apperr.New(http.StatusNotFound, identitycodes.SSHKeyNotFound, "the public key does not exist", nil)
)

const (
	maxSSHKeyNameRunes = 100
	sshKeyTouchEvery   = time.Minute
)

// SSHKeyService stores the public keys users register for the SSH gateway
// and authorizes gateway logins with them.
type SSHKeyService struct {
	db     database.Handle
	cfg    func() *config.Config
	now    func() time.Time
	mu     sync.Mutex
	revoke func(fingerprint string)
}

func NewSSHKeyService(db *gorm.DB, cfg func() *config.Config) *SSHKeyService {
	return &SSHKeyService{db: database.NewHandle(db), cfg: cfg, now: time.Now}
}

// SetRevokeHook is called with a key's fingerprint after it is deleted so
// open gateway connections using it can be closed.
func (s *SSHKeyService) SetRevokeHook(fn func(fingerprint string)) {
	s.mu.Lock()
	s.revoke = fn
	s.mu.Unlock()
}

func (s *SSHKeyService) List(ctx context.Context, username string) ([]api.SSHKey, error) {
	keys := []store.UserSSHKey{}
	err := s.db.For(ctx).WithContext(ctx).Where("username = ?", username).Order("created_at asc, id asc").Find(&keys).Error
	out := make([]api.SSHKey, len(keys))
	for i, key := range keys {
		out[i] = sshKeyFromRow(key)
	}
	return out, err
}

func sshKeyFromRow(key store.UserSSHKey) api.SSHKey {
	return api.SSHKey{
		ID: key.ID, Name: key.Name, PublicKey: key.PublicKey, Fingerprint: key.Fingerprint,
		CreatedAt: key.CreatedAt, LastUsedAt: key.LastUsedAt,
	}
}

func (s *SSHKeyService) HasKey(ctx context.Context, username string) bool {
	var n int64
	return s.db.For(ctx).WithContext(ctx).Model(&store.UserSSHKey{}).Where("username = ?", username).Count(&n).Error == nil && n > 0
}

// Add registers publicKey for username. An empty name uses the key comment.
func (s *SSHKeyService) Add(ctx context.Context, username, name, publicKey string) (api.SSHKey, error) {
	key, comment, err := sshkey.ParseSSHPublicKey(publicKey)
	if err != nil {
		return api.SSHKey{}, err
	}
	fingerprint := ssh.FingerprintSHA256(key)
	name = strings.TrimSpace(name)
	if name == "" {
		name = comment
	}
	if name == "" {
		name = key.Type()
	}
	if utf8.RuneCountInString(name) > maxSSHKeyNameRunes {
		name = string([]rune(name)[:maxSSHKeyNameRunes])
	}
	row := &store.UserSSHKey{
		Username: username, Name: name, Fingerprint: fingerprint,
		PublicKey: sshkey.Canonical(key), CreatedAt: s.now(),
	}
	err = s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&store.UserSSHKey{}).Where("fingerprint = ?", fingerprint).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrSSHKeyExists
		}
		if err := tx.Model(&store.UserSSHKey{}).Where("username = ?", username).Count(&n).Error; err != nil {
			return err
		}
		if n >= maxSSHKeysPerUser {
			return ErrSSHKeyLimit
		}
		return tx.Create(row).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique") {
			return api.SSHKey{}, ErrSSHKeyExists
		}
		return api.SSHKey{}, err
	}
	return sshKeyFromRow(*row), nil
}

// Delete removes one of username's keys and disconnects sessions using it.
func (s *SSHKeyService) Delete(ctx context.Context, username string, id uint) error {
	db := s.db.For(ctx).WithContext(ctx)
	var row store.UserSSHKey
	if err := db.Where("id = ? AND username = ?", id, username).First(&row).Error; err != nil {
		return ErrSSHKeyNotFound
	}
	if err := db.Delete(&store.UserSSHKey{}, row.ID).Error; err != nil {
		return err
	}
	s.mu.Lock()
	revoke := s.revoke
	s.mu.Unlock()
	if revoke != nil {
		revoke(row.Fingerprint)
	}
	return nil
}

// AuthorizeSSHKey requires an active account and honors the live admin setting.
func (s *SSHKeyService) AuthorizeSSHKey(ctx context.Context, fingerprint, canonicalPublicKey string) (api.SSHIdentity, error) {
	db := s.db.For(ctx).WithContext(ctx)
	var row store.UserSSHKey
	if err := db.Where("fingerprint = ?", fingerprint).First(&row).Error; err != nil {
		return api.SSHIdentity{}, errors.New("key not registered")
	}
	if row.PublicKey != canonicalPublicKey {
		return api.SSHIdentity{}, errors.New("key not registered")
	}
	var user store.Account
	if err := db.Select("is_admin").Where("username = ? AND disabled = ?", row.Username, false).Take(&user).Error; err != nil {
		return api.SSHIdentity{}, errors.New("account is unavailable")
	}
	if s.cfg == nil {
		return api.SSHIdentity{}, errors.New("SSH gateway is unconfigured")
	}
	cfg := s.cfg()
	if cfg == nil {
		return api.SSHIdentity{}, errors.New("SSH gateway is unconfigured")
	}
	if cfg.AdminsOnly && !user.IsAdmin {
		return api.SSHIdentity{}, errors.New("the SSH gateway is limited to admins")
	}
	now := s.now()
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) >= sshKeyTouchEvery {
		_ = db.Model(&store.UserSSHKey{}).Where("id = ?", row.ID).Update("last_used_at", now).Error
	}
	return api.SSHIdentity{Username: row.Username, Fingerprint: fingerprint}, nil
}
