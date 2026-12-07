package auth

// Test-only helpers (compiled with tests only) so auth_test can mint sessions
// without exporting production API surface.

func (s *Service) CreateSession(username string) (*IssuedSession, error) {
	user, err := findAccount(s.db, username)
	if err != nil {
		return nil, err
	}
	return s.createSession(s.db, user)
}
