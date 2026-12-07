package auth

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	identityrows "github.com/cocofhu/grasp/internal/identity/compatrows"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

func freshAuth(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	return NewService(db, nil), db
}

func TestSetupCodeRotationExpiryAndConcurrentUse(t *testing.T) {
	s, db := freshAuth(t)
	const password = "long setup password"
	old, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	expired, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.setup(old, "owner", password); !errors.Is(err, errSetupCode) {
		t.Fatalf("superseded code: %v", err)
	}
	if err := db.Model(&identityrows.Installation{}).Where("id = ?", models.InstallationRowID).
		UpdateColumn("setup_expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.setup(expired, "owner", password); !errors.Is(err, errSetupCode) {
		t.Fatalf("expired code: %v", err)
	}
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.installation()
	if err != nil || state.SetupCodeHash == code || state.SetupCodeHash == "" {
		t.Fatalf("setup hash was not stored: %v", err)
	}
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, user := range []string{"owner", "other"} {
		workers.Go(func() {
			_, err := s.setup(code, user, password)
			results <- err
		})
	}
	workers.Wait()
	close(results)
	var successes int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case !errors.Is(err, errSetupComplete):
			t.Fatalf("second setup: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("completed setups: %d", successes)
	}
	if _, err := s.IssueSetupCode(); !errors.Is(err, errSetupComplete) {
		t.Fatalf("issued a code after setup: %v", err)
	}
	var account identityrows.Account
	if err := db.Take(&account).Error; err != nil || !account.IsAdmin || account.PasswordHash == password {
		t.Fatalf("first administrator was not persisted: %v", err)
	}
	if _, err := s.Login(account.Username, password); err != nil {
		t.Fatal(err)
	}
}

func TestAccountChangesPreserveLastAdminAndRevokeSessions(t *testing.T) {
	s, _ := freshAuth(t)
	const initial = "initial-password"
	const replacement = "replacement-password"
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	admin, err := s.setup(code, "OWNER", initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createAccount(admin.Session, "member", initial, false); err != nil {
		t.Fatal(err)
	}
	member, err := s.Login("MEMBER", initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createAccount(member.Session, "denied", initial, true); !errors.Is(err, errForbidden) {
		t.Fatalf("member created an administrator: %v", err)
	}
	disabled := true
	if _, err := s.updateAccount(admin.Session, admin.Username, accountPatch{Disabled: &disabled}); !errors.Is(err, errLastAdmin) {
		t.Fatalf("last admin disabled: %v", err)
	}
	if err := s.resetPassword(admin.Session, member.Username, replacement); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateSession(member.Token); err == nil {
		t.Fatal("reset did not revoke existing session")
	}
	member, err = s.Login(member.Username, replacement)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.changePassword(member.Session, replacement, initial); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateSession(member.Token); err == nil {
		t.Fatal("password change did not revoke existing session")
	}
	if _, err := s.createAccount(admin.Session, "backup", initial, true); err != nil {
		t.Fatal(err)
	}
	backup, err := s.Login("backup", initial)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, actor := range []*identityrows.Session{admin.Session, backup.Session} {
		workers.Go(func() {
			_, err := s.updateAccount(actor, actor.Username, accountPatch{Disabled: &disabled})
			results <- err
		})
	}
	workers.Wait()
	close(results)
	var success, lastAdmin int
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, errLastAdmin):
			lastAdmin++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || lastAdmin != 1 {
		t.Fatalf("disable results: %d succeeded and %d protected", success, lastAdmin)
	}
}

func TestConnectionClosesWhenSessionIsRevoked(t *testing.T) {
	s, db := freshAuth(t)
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := s.setup(code, "owner", "long setup password")
	if err != nil {
		t.Fatal(err)
	}
	server, client := net.Pipe()
	defer func() { _ = server.Close(); _ = client.Close() }()
	writer := sessionWriter{service: s, sessionID: sess.ID, expiresAt: sess.ExpiresAt}
	var unavailable atomic.Bool
	unavailable.Store(true)
	checked := make(chan struct{}, 1)
	if err := db.Callback().Query().Before("gorm:query").Register("test:transient-outage", func(tx *gorm.DB) {
		if unavailable.Load() {
			_ = tx.AddError(errors.New("temporary database outage"))
			select {
			case checked <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	go writer.checkSession(t.Context(), server, 15*time.Millisecond)
	select {
	case <-checked:
	case <-time.After(time.Second):
		t.Fatal("the connection did not recheck the session")
	}
	if err := client.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if _, err := client.Read(b[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("a transient database error disconnected the session: %v", err)
	}
	unavailable.Store(false)
	if err := db.Delete(sess.Session).Error; err != nil {
		t.Fatal(err)
	}
	if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Read(b[:]); err == nil {
		t.Fatal("connection stayed open")
	} else if nerr, ok := err.(net.Error); ok && nerr.Timeout() {
		t.Fatal("connection was not closed by session revalidation")
	}
}

func TestNetworkDatabaseSetupAndRestart(t *testing.T) {
	for _, driver := range []string{"postgres", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			var dsn string
			if driver == "postgres" {
				dsn = databasetest.PostgresDSN(t)
			} else {
				dsn = databasetest.MySQLDSN(t)
			}
			cfg := config.DatabaseConfig{Driver: config.DatabaseDriver(driver), DSN: dsn}
			root := t.TempDir()
			db, err := databasetest.OpenWithFiles(cfg, root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			s := NewService(db, nil)
			codeDB, err := database.OpenExisting(cfg)
			if err != nil {
				t.Fatal(err)
			}
			code, err := NewService(codeDB, nil).IssueSetupCode()
			_ = database.Close(codeDB)
			if err != nil {
				t.Fatal(err)
			}
			session, err := s.setup(code, "owner", "fixture-setup-password")
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("ALTER TABLE workspaces DROP COLUMN description").Error; err != nil {
				t.Fatal(err)
			}
			if err := database.Close(db); err != nil {
				t.Fatal(err)
			}
			reopened, err := databasetest.OpenWithFiles(cfg, root)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = database.Close(reopened) }()
			if !reopened.Migrator().HasColumn(&models.Workspace{}, "description") {
				t.Fatal("reopen did not update the recognized schema")
			}
			restarted := NewService(reopened, nil)
			if _, err := restarted.ValidateSession(session.Token); err != nil || !restarted.IsAdmin("owner") {
				t.Fatalf("administrator session did not survive restart: %v", err)
			}
			if _, err := restarted.Login("owner", "fixture-setup-password"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
