package auth_test

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
)

func TestValidateRedirect(t *testing.T) {
	cases := map[string]string{
		"":            "/",
		"/projects":   "/projects",
		"//evil.com":  "/",
		"http://x":    "/",
		"/sandbox/1/": "/sandbox/1/",
	}
	for in, want := range cases {
		if got := authhttp.ValidateRedirect(in); got != want {
			t.Fatalf("%q => %q want %q", in, got, want)
		}
	}
}

func TestLoginLogoutSession(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "admin", "secret", false)
	svc := auth.NewService(db, nil)

	sess, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if sess.Username != "admin" {
		t.Fatalf("username: %s", sess.Username)
	}
	if sess.ExpiresAt.Before(time.Now().Add(167 * time.Hour)) {
		t.Fatalf("expires too soon: %v", sess.ExpiresAt)
	}

	got, err := svc.ValidateSession(t.Context(), sess.Token)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if got.ID != sess.ID || got.ID == sess.Token {
		t.Fatal("the stored session ID is not a separate token digest")
	}
	if _, err := svc.ValidateSession(t.Context(), got.ID); err == nil {
		t.Fatal("accepted a database digest as a bearer token")
	}

	if _, err := svc.Login(t.Context(), "admin", "wrong"); err == nil {
		t.Fatal("expected login failure")
	}

	if err := svc.DeleteSession(t.Context(), sess.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateSession(t.Context(), sess.Token); err == nil {
		t.Fatal("expected expired session")
	}
}
