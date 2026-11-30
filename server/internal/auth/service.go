// Package auth implements database-backed login and server-side sessions.
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/models"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	CookieName     = "cf_session"
	ErrInvalidCred = "用户名或密码错误"
)

// This hash is used only to make a missing account take the same bcrypt path.
var dummyPasswordHash = []byte("$2a$10$uY8WbiYomXtRmC/IEZxUiuFftTkf4wnxg3qLiu42jqwIR3SvrhMjK")

var errInvalidCredentials = errors.New(ErrInvalidCred)

// Service handles accounts, login and session revocation.
type Service struct {
	db           *gorm.DB
	cfg          func() *config.Config
	attemptMu    sync.Mutex
	attemptStart time.Time
	attempts     map[string]int
}

func NewService(db *gorm.DB, cfg func() *config.Config) *Service {
	return &Service{db: db, cfg: cfg}
}

func (s *Service) Login(username, password string) (*models.Session, error) {
	user, err := findAccount(s.db, normalizeUsername(username))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	hash := dummyPasswordHash
	if err == nil && !user.Disabled {
		hash = []byte(user.PasswordHash)
	}
	if len(password) > 72 || bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || err != nil || user.Disabled {
		return nil, errInvalidCredentials
	}
	_ = s.db.Where("expires_at <= ?", time.Now()).Delete(&models.Session{}).Error
	return s.createSession(s.db, user)
}

func (s *Service) createSession(db *gorm.DB, user models.Account) (*models.Session, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	cfg := config.AuthConfig{}
	if s.cfg != nil {
		if snapshot := s.cfg(); snapshot != nil {
			cfg = snapshot.Auth
		}
	}
	now := time.Now()
	sess := &models.Session{
		ID: token, Username: user.Username, AccountVersion: user.Version,
		ExpiresAt: now.Add(cfg.SessionTTLDuration()), CreatedAt: now,
	}
	return sess, db.Create(sess).Error
}

func (s *Service) ValidateSession(token string) (*models.Session, error) {
	return validateSession(s.db, token)
}

func validateSession(db *gorm.DB, token string) (*models.Session, error) {
	if token == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var sess models.Session
	err := db.Select("sessions.*").
		Joins("JOIN accounts ON accounts.username = sessions.username AND accounts.version = sessions.account_version").
		Where("sessions.id = ? AND sessions.expires_at > ? AND accounts.disabled = ?", token, time.Now(), false).
		Take(&sess).Error
	return &sess, err
}

func (s *Service) DeleteSession(token string) error {
	if token == "" {
		return nil
	}
	return s.db.Delete(&models.Session{}, "id = ?", token).Error
}

func (s *Service) IsAdmin(username string) bool {
	user, err := findAccount(s.db, username)
	return err == nil && !user.Disabled && user.IsAdmin
}

func findAccount(db *gorm.DB, username string) (models.Account, error) {
	var user models.Account
	err := db.Take(&user, "username = ?", username).Error
	return user, err
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ValidateRedirect returns a same-origin path.
func ValidateRedirect(redirect string) string {
	if !strings.HasPrefix(redirect, "/") || strings.HasPrefix(redirect, "//") ||
		strings.ContainsRune(redirect, '\\') || strings.ContainsFunc(redirect, func(r rune) bool { return r <= 0x1f || r == 0x7f }) {
		return "/"
	}
	return redirect
}
