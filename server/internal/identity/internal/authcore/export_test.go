package auth

import "context"

// Test-only helpers (compiled with tests only) so auth_test can mint sessions
// without exporting production API surface.

func (s *Service) CreateSession(username string) (*IssuedSession, error) {
	db := s.db.For(context.Background())
	user, err := findAccount(db, username)
	if err != nil {
		return nil, err
	}
	return s.createSession(db, user)
}
