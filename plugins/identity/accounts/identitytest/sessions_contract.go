package identitytest

import (
	"errors"
	"net/http"
	"testing"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
)

const fixtureSessionTTL = 2*time.Hour + 15*time.Minute

var (
	fixtureAlice = LoginAccount{Username: "alice", Password: "fixture-alice-password", Admin: true}
	fixtureBob   = LoginAccount{Username: "bob", Password: "fixture-bob-password"}
)

// RunSessionsContract exercises login, validation and revocation against fresh
// session stores with the same two fixture accounts and configured lifetime.
func RunSessionsContract(t *testing.T, open func(*testing.T, []LoginAccount, time.Duration) SessionsFixture) {
	t.Helper()
	for _, test := range []struct {
		name string
		run  func(*testing.T, SessionsFixture)
	}{
		{"normalize_login_and_revoke_only_one_session", checkSessionRevocation},
		{"invalid_credentials", checkInvalidCredentials},
		{"expired_sessions_are_inactive", checkExpiration},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.run(t, open(t, []LoginAccount{fixtureAlice, fixtureBob}, fixtureSessionTTL))
		})
	}
}

func checkSessionRevocation(t *testing.T, fixture SessionsFixture) {
	t.Helper()
	ctx, sessions := t.Context(), fixture.Sessions
	first := requireLogin(t, sessions, " \tALICE ", fixtureAlice, "alice")
	second := requireLogin(t, sessions, "alice", fixtureAlice, "alice")
	other := requireLogin(t, sessions, "bob", fixtureBob, "bob")
	if first.ID == second.ID || first.Token == second.Token || first.ID == first.Token || second.ID == second.Token {
		t.Fatal("issued sessions did not have distinct record and bearer identities")
	}
	byToken, err := sessions.ValidateSession(ctx, first.Token)
	requireSameSession(t, byToken, err, first.Session)
	byID, err := sessions.ActiveSession(ctx, first.ID)
	requireSameSession(t, byID, err, first.Session)
	_, err = sessions.ValidateSession(ctx, first.ID)
	requireAuthCode(t, err, apperr.AuthenticationRequired)
	if !sessions.IsAdmin(ctx, "alice") || sessions.IsAdmin(ctx, "bob") {
		t.Fatal("the canonical accounts lost their admin roles")
	}

	if err := sessions.DeleteSession(ctx, first.Token); err != nil {
		t.Fatal(err)
	}
	_, err = sessions.ValidateSession(ctx, first.Token)
	requireAuthCode(t, err, apperr.AuthenticationRequired)
	_, err = sessions.ActiveSession(ctx, first.ID)
	requireAuthCode(t, err, apperr.AuthenticationRequired)
	for _, remaining := range []*api.IssuedSession{second, other} {
		got, err := sessions.ValidateSession(ctx, remaining.Token)
		requireSameSession(t, got, err, remaining.Session)
	}
}

func checkInvalidCredentials(t *testing.T, fixture SessionsFixture) {
	t.Helper()
	for _, username := range []string{"alice", "missing-user"} {
		issued, err := fixture.Sessions.Login(t.Context(), username, "wrong-fixture-password")
		if issued != nil {
			t.Fatal("invalid credentials issued a session")
		}
		requireAuthCode(t, err, identitycodes.InvalidCredentials)
	}
}

func checkExpiration(t *testing.T, fixture SessionsFixture) {
	t.Helper()
	ctx := t.Context()
	issued := requireLogin(t, fixture.Sessions, "alice", fixtureAlice, "alice")
	if err := fixture.SetExpiry(issued.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, err := fixture.Sessions.ValidateSession(ctx, issued.Token)
	requireAuthCode(t, err, apperr.AuthenticationRequired)
	_, err = fixture.Sessions.ActiveSession(ctx, issued.ID)
	requireAuthCode(t, err, apperr.AuthenticationRequired)
}

func requireLogin(t *testing.T, sessions api.Sessions, username string, account LoginAccount, canonical string) *api.IssuedSession {
	t.Helper()
	got, err := sessions.Login(t.Context(), username, account.Password)
	if err != nil || got == nil || got.Session == nil {
		t.Fatalf("Login did not issue a session: %v", err)
	}
	if got.Username != canonical || got.ID == "" || got.Token == "" || got.CreatedAt.IsZero() || got.ExpiresAt.Sub(got.CreatedAt) != fixtureSessionTTL {
		t.Fatalf("Login for %q returned session %+v", canonical, got.Session)
	}
	return got
}

func requireSameSession(t *testing.T, got *api.Session, err error, want *api.Session) {
	t.Helper()
	if err != nil || got == nil || got.ID != want.ID || got.Username != want.Username || got.AccountVersion != want.AccountVersion ||
		!got.CreatedAt.Equal(want.CreatedAt) || !got.ExpiresAt.Equal(want.ExpiresAt) {
		t.Fatalf("session = %+v, error %v, want %+v", got, err, want)
	}
}

func requireAuthCode(t *testing.T, err error, code apperr.Code) {
	t.Helper()
	var failure *apperr.Error
	if !errors.As(err, &failure) || failure.Status != http.StatusUnauthorized || failure.Code != code {
		t.Fatalf("error = %v, want HTTP 401 and %s", err, code)
	}
}
