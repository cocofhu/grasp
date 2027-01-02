// Package auth implements database-backed login and server-side sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api/accountname"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	"github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

const ErrInvalidCred = "invalid username or password"

// This hash is used only to make a missing account take the same bcrypt path.
var dummyPasswordHash = []byte("$2a$10$uY8WbiYomXtRmC/IEZxUiuFftTkf4wnxg3qLiu42jqwIR3SvrhMjK")

var errInvalidCredentials = errors.New(ErrInvalidCred)

// Service handles accounts, login and session revocation.
type Service struct {
	Audit api.AuditChange
	Redis *redis.Client
	db    database.Handle
	cfg   func() *settings.Config
}

// IssuedSession carries the bearer token only when issuing a cookie.
type IssuedSession struct {
	*store.Session
	Token string `json:"-"`
}

func NewService(db *gorm.DB, cfg func() *settings.Config) *Service {
	return &Service{db: database.NewHandle(db), cfg: cfg}
}

func (s *Service) Login(ctx context.Context, username, password string) (*IssuedSession, error) {
	db := s.db.For(ctx).WithContext(ctx)
	user, err := findAccount(db, accountname.Normalize(username))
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
	_ = db.Where("expires_at <= ?", time.Now()).Delete(&store.Session{}).Error
	return s.createSession(db, user)
}

func (s *Service) createSession(db *gorm.DB, user store.Account) (*IssuedSession, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	cfg := settings.AuthConfig{}
	if s.cfg != nil {
		if snapshot := s.cfg(); snapshot != nil {
			cfg = snapshot.Auth
		}
	}
	now := db.NowFunc()
	sess := &store.Session{
		ID: tokenDigest(token), Username: user.Username, AccountVersion: user.Version,
		ExpiresAt: now.Add(cfg.SessionTTLDuration()), CreatedAt: now,
	}
	if err := db.Create(sess).Error; err != nil {
		return nil, err
	}
	return &IssuedSession{Session: sess, Token: token}, nil
}

func (s *Service) ValidateSession(ctx context.Context, token string) (*store.Session, error) {
	if token == "" {
		return nil, gorm.ErrRecordNotFound
	}
	return findActiveSession(s.db.For(ctx).WithContext(ctx), tokenDigest(token))
}

func findActiveSession(db *gorm.DB, id string) (*store.Session, error) {
	var sess store.Session
	err := db.Select("sessions.*").
		Joins("JOIN accounts ON accounts.username = sessions.username AND accounts.version = sessions.account_version").
		Where("sessions.id = ? AND sessions.expires_at > ? AND accounts.disabled = ?", id, time.Now(), false).
		Take(&sess).Error
	return &sess, err
}

func (s *Service) DeleteSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.db.For(ctx).WithContext(ctx).Delete(&store.Session{}, "id = ?", tokenDigest(token)).Error
}

// CheckMembership reads the account on each use, including operations
// dispatched long after their admitting HTTP session has ended.
func (s *Service) CheckMembership(ctx context.Context, username string) error {
	var user store.Account
	err := s.db.For(ctx).WithContext(ctx).Select("username", "disabled").Take(&user, "username = ?", username).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (user.Disabled || username == "" || user.Username != username) {
		return errors.New("account is not active")
	}
	return err
}

func (s *Service) IsAdmin(ctx context.Context, username string) bool {
	user, err := findAccount(s.db.For(ctx).WithContext(ctx), username)
	return err == nil && !user.Disabled && user.IsAdmin
}

func findAccount(db *gorm.DB, username string) (store.Account, error) {
	var user store.Account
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

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
