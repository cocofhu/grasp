// Package identitytest provides test doubles and contracts for Identity.
package identitytest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

// LoginAccount describes a fixture account that can start a session.
type LoginAccount struct {
	Username string
	Password string
	Admin    bool
}

// SessionsFixture holds a sessions implementation and a way to set the
// expiry of a session already issued by it.
type SessionsFixture struct {
	Sessions  api.Sessions
	SetExpiry func(id string, deadline time.Time) error
}

type memorySessions struct {
	mu       sync.Mutex
	accounts map[string]LoginAccount
	sessions map[string]api.Session
	next     uint64
	ttl      time.Duration
}

// NewSessions creates a session fixture backed by memory.
func NewSessions(accounts []LoginAccount, ttl time.Duration) SessionsFixture {
	store := &memorySessions{accounts: make(map[string]LoginAccount), sessions: make(map[string]api.Session), ttl: ttl}
	for _, account := range accounts {
		store.accounts[account.Username] = account
	}
	return SessionsFixture{Sessions: store, SetExpiry: store.setExpiry}
}

func (s *memorySessions) Login(_ context.Context, username, password string) (*api.IssuedSession, error) {
	account, ok := s.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok || account.Password != password || len(password) > 72 {
		return nil, apperr.New(http.StatusUnauthorized, identitycodes.InvalidCredentials, "invalid username or password", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	now := time.Now()
	session := api.Session{
		ID: fmt.Sprintf("fixture-session-%d", s.next), Username: account.Username, AccountVersion: 1,
		CreatedAt: now, ExpiresAt: now.Add(s.ttl),
	}
	token := fmt.Sprintf("fixture-bearer-%d", s.next)
	s.sessions[token] = session
	return &api.IssuedSession{Session: &session, Token: token}, nil
}

func (s *memorySessions) ValidateSession(_ context.Context, token string) (*api.Session, error) {
	if token == "" {
		return nil, missingSession()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[token]
	if !ok || !time.Now().Before(session.ExpiresAt) {
		return &api.Session{}, missingSession()
	}
	return &session, nil
}

func (s *memorySessions) ActiveSession(ctx context.Context, id string) (*api.Session, error) {
	if err := ctx.Err(); err != nil {
		return &api.Session{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, session := range s.sessions {
		if session.ID == id && now.Before(session.ExpiresAt) {
			return &session, nil
		}
	}
	return &api.Session{}, missingSession()
}

func (s *memorySessions) DeleteSession(_ context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
	return nil
}

func (s *memorySessions) IsAdmin(_ context.Context, username string) bool {
	return s.accounts[username].Admin
}

func (s *memorySessions) setExpiry(id string, deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, session := range s.sessions {
		if session.ID == id {
			session.ExpiresAt = deadline
			s.sessions[token] = session
			return nil
		}
	}
	return errors.New("no fixture session with that ID")
}

func missingSession() error {
	return apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil)
}
