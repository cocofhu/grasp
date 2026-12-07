package services

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/config"
	models "github.com/cocofhu/grasp/internal/identity/compatrows"
	"github.com/cocofhu/grasp/internal/sshgateway"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

const maxSSHKeysPerUser = 20

var (
	ErrSSHKeyInvalid     = apperr.New(http.StatusBadRequest, apperr.SSHKeyInvalid, "this is not a valid SSH public key; paste a whole line from ~/.ssh/*.pub", nil)
	ErrSSHKeyLimit       = apperr.New(http.StatusBadRequest, apperr.SSHKeyLimit, fmt.Sprintf("an account can register at most %d public keys", maxSSHKeysPerUser), map[string]any{"max": maxSSHKeysPerUser})
	ErrSSHKeyExists      = apperr.New(http.StatusConflict, apperr.SSHKeyExists, "this public key is already registered", nil)
	ErrSSHKeyNotFound    = apperr.New(http.StatusNotFound, apperr.SSHKeyNotFound, "the public key does not exist", nil)
	errSSHKeyRSATooShort = apperr.New(http.StatusBadRequest, apperr.SSHKeyRSATooShort, "an RSA public key needs at least 2048 bits", nil)
)

const (
	maxSSHKeyNameRunes = 100
	sshKeyTouchEvery   = time.Minute
)

// allowedSSHKeyTypes excludes DSA, which OpenSSH itself has dropped.
var allowedSSHKeyTypes = map[string]bool{
	ssh.KeyAlgoED25519:    true,
	ssh.KeyAlgoSKED25519:  true,
	ssh.KeyAlgoECDSA256:   true,
	ssh.KeyAlgoECDSA384:   true,
	ssh.KeyAlgoECDSA521:   true,
	ssh.KeyAlgoSKECDSA256: true,
	ssh.KeyAlgoRSA:        true,
}

// SSHKeyService stores the public keys users register for the SSH gateway
// and authorizes gateway logins with them.
type SSHKeyService struct {
	db     *gorm.DB
	cfg    func() *config.Config
	now    func() time.Time
	mu     sync.Mutex
	revoke func(fingerprint string)
}

func NewSSHKeyService(db *gorm.DB, cfg func() *config.Config) *SSHKeyService {
	return &SSHKeyService{db: db, cfg: cfg, now: time.Now}
}

// SetRevokeHook is called with a key's fingerprint after it is deleted so
// open gateway connections using it can be closed.
func (s *SSHKeyService) SetRevokeHook(fn func(fingerprint string)) {
	s.mu.Lock()
	s.revoke = fn
	s.mu.Unlock()
}

func (s *SSHKeyService) List(username string) ([]models.UserSSHKey, error) {
	keys := []models.UserSSHKey{}
	err := s.db.Where("username = ?", username).Order("created_at asc, id asc").Find(&keys).Error
	return keys, err
}

func (s *SSHKeyService) HasKey(username string) bool {
	var n int64
	return s.db.Model(&models.UserSSHKey{}).Where("username = ?", username).Count(&n).Error == nil && n > 0
}

// ParseSSHPublicKey validates one authorized_keys line and returns the key
// and its comment.
func ParseSSHPublicKey(line string) (ssh.PublicKey, string, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return nil, "", ErrSSHKeyInvalid
	}
	key, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return nil, "", ErrSSHKeyInvalid
	}
	if !allowedSSHKeyTypes[key.Type()] {
		return nil, "", apperr.New(http.StatusBadRequest, apperr.SSHKeyTypeUnsupported, key.Type()+" keys are not supported; use ed25519, ECDSA or RSA", map[string]any{"type": key.Type()})
	}
	if crypto, ok := key.(ssh.CryptoPublicKey); ok {
		if rsaKey, ok := crypto.CryptoPublicKey().(*rsa.PublicKey); ok && rsaKey.N.BitLen() < 2048 {
			return nil, "", errSSHKeyRSATooShort
		}
	}
	return key, strings.TrimSpace(comment), nil
}

// Add registers publicKey for username. An empty name uses the key comment.
func (s *SSHKeyService) Add(username, name, publicKey string) (*models.UserSSHKey, error) {
	key, comment, err := ParseSSHPublicKey(publicKey)
	if err != nil {
		return nil, err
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
	row := &models.UserSSHKey{
		Username: username, Name: name, Fingerprint: fingerprint,
		PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), CreatedAt: s.now(),
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&models.UserSSHKey{}).Where("fingerprint = ?", fingerprint).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrSSHKeyExists
		}
		if err := tx.Model(&models.UserSSHKey{}).Where("username = ?", username).Count(&n).Error; err != nil {
			return err
		}
		if n >= maxSSHKeysPerUser {
			return ErrSSHKeyLimit
		}
		return tx.Create(row).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrSSHKeyExists
		}
		return nil, err
	}
	return row, nil
}

// Delete removes one of username's keys and disconnects sessions using it.
func (s *SSHKeyService) Delete(username string, id uint) error {
	var row models.UserSSHKey
	if err := s.db.Where("id = ? AND username = ?", id, username).First(&row).Error; err != nil {
		return ErrSSHKeyNotFound
	}
	if err := s.db.Delete(&models.UserSSHKey{}, row.ID).Error; err != nil {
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

// AuthorizeKey implements sshgateway.Authorizer. The owning account must
// be active in the database (and be an admin when admins_only is set).
func (s *SSHKeyService) AuthorizeKey(key ssh.PublicKey) (sshgateway.Identity, error) {
	fingerprint := ssh.FingerprintSHA256(key)
	var row models.UserSSHKey
	if err := s.db.Where("fingerprint = ?", fingerprint).First(&row).Error; err != nil {
		return sshgateway.Identity{}, errors.New("key not registered")
	}
	if row.PublicKey != strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) {
		return sshgateway.Identity{}, errors.New("key not registered")
	}
	var user models.Account
	if err := s.db.Select("is_admin").Where("username = ? AND disabled = ?", row.Username, false).Take(&user).Error; err != nil {
		return sshgateway.Identity{}, errors.New("account is unavailable")
	}
	if s.cfg == nil {
		return sshgateway.Identity{}, errors.New("SSH gateway is unconfigured")
	}
	cfg := s.cfg()
	if cfg == nil {
		return sshgateway.Identity{}, errors.New("SSH gateway is unconfigured")
	}
	if cfg.SSHGateway.AdminsOnly && !user.IsAdmin {
		return sshgateway.Identity{}, errors.New("the SSH gateway is limited to admins")
	}
	now := s.now()
	if row.LastUsedAt == nil || now.Sub(*row.LastUsedAt) >= sshKeyTouchEvery {
		_ = s.db.Model(&models.UserSSHKey{}).Where("id = ?", row.ID).Update("last_used_at", now).Error
	}
	return sshgateway.Identity{Username: row.Username, Fingerprint: fingerprint}, nil
}
