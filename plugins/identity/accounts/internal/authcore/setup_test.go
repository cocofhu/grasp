package auth

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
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
	old, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	expired, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.setup(t.Context(), old, "owner", password); !errors.Is(err, errSetupCode) {
		t.Fatalf("superseded code: %v", err)
	}
	if err := db.Model(&store.Installation{}).Where("id = ?", store.InstallationRowID).
		UpdateColumn("setup_expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.setup(t.Context(), expired, "owner", password); !errors.Is(err, errSetupCode) {
		t.Fatalf("expired code: %v", err)
	}
	code, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.installation(t.Context())
	if err != nil || state.SetupCodeHash == code || state.SetupCodeHash == "" {
		t.Fatalf("setup hash was not stored: %v", err)
	}
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, user := range []string{"owner", "other"} {
		workers.Go(func() {
			_, err := s.setup(t.Context(), code, user, password)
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
	if _, err := s.IssueSetupCode(t.Context()); !errors.Is(err, errSetupComplete) {
		t.Fatalf("issued a code after setup: %v", err)
	}
	var account store.Account
	if err := db.Take(&account).Error; err != nil || !account.IsAdmin || account.PasswordHash == password {
		t.Fatalf("first administrator was not persisted: %v", err)
	}
	if _, err := s.Login(t.Context(), account.Username, password); err != nil {
		t.Fatal(err)
	}
}

func TestAccountChangesPreserveLastAdminAndRevokeSessions(t *testing.T) {
	s, _ := freshAuth(t)
	const initial = "initial-password"
	const replacement = "replacement-password"
	code, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	admin, err := s.setup(t.Context(), code, "OWNER", initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createAccount(t.Context(), admin.Session, "member", initial, false); err != nil {
		t.Fatal(err)
	}
	member, err := s.Login(t.Context(), "MEMBER", initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createAccount(t.Context(), member.Session, "denied", initial, true); !errors.Is(err, errForbidden) {
		t.Fatalf("member created an administrator: %v", err)
	}
	disabled := true
	if _, err := s.updateAccount(t.Context(), admin.Session, admin.Username, accountPatch{Disabled: &disabled}); !errors.Is(err, errLastAdmin) {
		t.Fatalf("last admin disabled: %v", err)
	}
	if err := s.resetPassword(t.Context(), admin.Session, member.Username, replacement); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateSession(t.Context(), member.Token); err == nil {
		t.Fatal("reset did not revoke existing session")
	}
	member, err = s.Login(t.Context(), member.Username, replacement)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.changePassword(t.Context(), member.Session, replacement, initial); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateSession(t.Context(), member.Token); err == nil {
		t.Fatal("password change did not revoke existing session")
	}
	if _, err := s.createAccount(t.Context(), admin.Session, "backup", initial, true); err != nil {
		t.Fatal(err)
	}
	backup, err := s.Login(t.Context(), "backup", initial)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, actor := range []*store.Session{admin.Session, backup.Session} {
		workers.Go(func() {
			_, err := s.updateAccount(t.Context(), actor, actor.Username, accountPatch{Disabled: &disabled})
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

func TestNetworkDatabaseSetupAndRestart(t *testing.T) {
	for _, driver := range []string{"postgres", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			var dsn string
			if driver == "postgres" {
				dsn = databasetest.PostgresDSN(t)
			} else {
				dsn = databasetest.MySQLDSN(t)
			}
			cfg := storageconfig.DatabaseConfig{Driver: storageconfig.DatabaseDriver(driver), DSN: dsn}
			checkDatabaseSetupAndRestart(t, cfg)
		})
	}
}

func checkDatabaseSetupAndRestart(t *testing.T, cfg storageconfig.DatabaseConfig) {
	t.Helper()
	root := t.TempDir()
	db, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	s := NewService(db, nil)
	codeDB, err := databasetest.OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	code, err := NewService(codeDB, nil).IssueSetupCode(t.Context())
	_ = database.Close(codeDB)
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.setup(t.Context(), code, "owner", "fixture-setup-password")
	if err != nil {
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
	restarted := NewService(reopened, nil)
	if _, err := restarted.ValidateSession(t.Context(), session.Token); err != nil || !restarted.IsAdmin(t.Context(), "owner") {
		t.Fatalf("administrator session did not survive restart: %v", err)
	}
	if _, err := restarted.Login(t.Context(), "owner", "fixture-setup-password"); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Exec("ALTER TABLE installation_profiles DROP COLUMN description").Error; err != nil {
		t.Fatal(err)
	}
	if adopted, err := databasetest.OpenWithFiles(cfg, root); err == nil || adopted != nil {
		t.Fatal("reopened a divergent database")
	}
	if reopened.Migrator().HasColumn(&installationschema.InstallationProfile{}, "description") || !restarted.IsAdmin(t.Context(), "owner") {
		t.Fatal("refusing the database changed its schema or administrator")
	}
}

func TestAuthPortsRollBackSetupWithCaller(t *testing.T) {
	service, db := freshAuth(t)
	auth := service.Ports()
	rollback := errors.New("abort setup")
	var token string
	err := db.Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(t.Context(), tx)
		code, err := auth.Installation.IssueSetupCode(ctx)
		if err != nil {
			return err
		}
		issued, err := auth.Installation.Setup(ctx, code, "owner", "long setup password")
		if err != nil {
			return err
		}
		token = issued.Token
		if _, err := auth.Sessions.ValidateSession(ctx, token); err != nil {
			return err
		}
		accounts, err := auth.Accounts.ListAccounts(ctx)
		if err != nil {
			return err
		}
		if len(accounts) != 1 || !auth.Sessions.IsAdmin(ctx, "owner") {
			return errors.New("account is not visible inside the caller transaction")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if required, err := auth.Installation.SetupRequired(t.Context()); err != nil || !required {
		t.Fatalf("installation state escaped rollback: required=%t, err=%v", required, err)
	}
	if _, err := auth.Sessions.ValidateSession(t.Context(), token); err == nil {
		t.Fatal("session escaped rollback")
	}
	if accounts, err := auth.Accounts.ListAccounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Fatalf("account escaped rollback: count=%d, err=%v", len(accounts), err)
	}
}
