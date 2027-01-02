package auth

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	"github.com/cocofhu/grasp/plugins/storage/database"
	storageconfig "github.com/cocofhu/grasp/plugins/storage/settings"
)

func authReplica(t *testing.T, db *gorm.DB, cache *miniredis.Miniredis) *Service {
	t.Helper()
	s := NewService(db, nil)
	s.Redis = redis.NewClient(&redis.Options{Addr: cache.Addr(), MaxRetries: -1})
	t.Cleanup(func() {
		if err := s.Redis.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func freshAuth(t *testing.T) (*Service, *gorm.DB, *miniredis.Miniredis) {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	cache := miniredis.RunT(t)
	return authReplica(t, db, cache), db, cache
}

func TestSetupCodeRotationExpiryAndConcurrentUse(t *testing.T) {
	s, db, cache := freshAuth(t)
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
	if ttl := cache.TTL(setupCodeKey); ttl != 30*time.Minute {
		t.Fatalf("setup code TTL: %v", ttl)
	}
	cache.FastForward(30 * time.Minute)
	if _, err := s.setup(t.Context(), expired, "owner", password); !errors.Is(err, errSetupCode) {
		t.Fatalf("expired code: %v", err)
	}
	code, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	digest, err := cache.Get(setupCodeKey)
	if err != nil || digest != tokenDigest(code) {
		t.Fatalf("setup hash was not stored: %v", err)
	}
	winner := setupOnReplicas(t, code, password, s, authReplica(t, db, cache))
	if !s.IsAdmin(t.Context(), winner.Username) {
		t.Fatal("first administrator is not active")
	}
	if cache.Exists(setupCodeKey) {
		t.Fatal("setup digest survived administrator creation")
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

func setupOnReplicas(t *testing.T, code, password string, first, second *Service) *IssuedSession {
	t.Helper()
	type result struct {
		session *IssuedSession
		err     error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for user, peer := range map[string]*Service{"owner": first, "other": second} {
		workers.Go(func() {
			session, err := peer.setup(t.Context(), code, user, password)
			results <- result{session, err}
		})
	}
	workers.Wait()
	close(results)
	var winner *IssuedSession
	for res := range results {
		switch {
		case res.err == nil:
			if winner != nil {
				t.Fatal("two replicas both completed setup")
			}
			winner = res.session
		case !errors.Is(res.err, errSetupComplete):
			t.Fatalf("concurrent setup: %v", res.err)
		}
	}
	if winner == nil {
		t.Fatal("neither replica completed setup")
	}
	return winner
}

func TestAccountChangesPreserveLastAdminAndRevokeSessions(t *testing.T) {
	s, db, cache := freshAuth(t)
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
		peer := authReplica(t, db, cache)
		workers.Go(func() {
			_, err := peer.updateAccount(t.Context(), actor, actor.Username, accountPatch{Disabled: &disabled})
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
	cache := miniredis.RunT(t)
	s := authReplica(t, db, cache)
	codeDB, err := databasetest.OpenExisting(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(codeDB) }()
	peer := authReplica(t, codeDB, cache)
	code, err := peer.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session := setupOnReplicas(t, code, "fixture-setup-password", s, peer)
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	reopened, err := databasetest.OpenWithFiles(cfg, root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close(reopened) }()
	cache.FlushAll()
	restarted := authReplica(t, reopened, cache)
	if _, err := restarted.ValidateSession(t.Context(), session.Token); err != nil || !restarted.IsAdmin(t.Context(), session.Username) {
		t.Fatalf("administrator session did not survive restart: %v", err)
	}
	if _, err := restarted.Login(t.Context(), session.Username, "fixture-setup-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.IssueSetupCode(t.Context()); !errors.Is(err, errSetupComplete) {
		t.Fatalf("restart reopened administrator setup: %v", err)
	}
}

func TestAuthPortsRollBackSetupWithCaller(t *testing.T) {
	service, db, _ := freshAuth(t)
	auth := service.Ports()
	rollback := errors.New("abort setup")
	var token string
	err := db.Transaction(func(tx *gorm.DB) error {
		ctx := database.WithTx(t.Context(), tx)
		code, err := auth.Setup.IssueSetupCode(ctx)
		if err != nil {
			return err
		}
		issued, err := auth.Setup.Setup(ctx, code, "owner", "long setup password")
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
	if required, err := auth.Setup.SetupRequired(t.Context()); err != nil || !required {
		t.Fatalf("setup state escaped rollback: required=%t, err=%v", required, err)
	}
	if _, err := auth.Sessions.ValidateSession(t.Context(), token); err == nil {
		t.Fatal("session escaped rollback")
	}
	if accounts, err := auth.Accounts.ListAccounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Fatalf("account escaped rollback: count=%d, err=%v", len(accounts), err)
	}
}

func TestSetupAuditFailureKeepsDigest(t *testing.T) {
	s, _, cache := freshAuth(t)
	code, err := s.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("audit failed")
	s.Audit = func(context.Context, string, string, string) error { return failed }
	if _, err := s.setup(t.Context(), code, "owner", "long setup password"); !errors.Is(err, failed) {
		t.Fatalf("audit failure: %v", err)
	}
	if !cache.Exists(setupCodeKey) || cache.Exists(setupLock) {
		t.Fatal("failed setup consumed the digest or leaked the lock")
	}
	s.Audit = nil
	if _, err := s.setup(t.Context(), code, "owner", "long setup password"); err != nil {
		t.Fatal(err)
	}
}

func TestAdministratorLeaseLossRollsBackAndPreservesNewOwner(t *testing.T) {
	s, _, cache := freshAuth(t)
	ctx := t.Context()
	code, err := s.IssueSetupCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := s.setup(ctx, code, "owner", "long setup password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createAccount(ctx, owner.Session, "backup", "fixture password", true); err != nil {
		t.Fatal(err)
	}
	s.Audit = func(context.Context, string, string, string) error {
		cache.FastForward(31 * time.Second)
		return cache.Set(adminLock, "new owner")
	}
	demote := false
	if _, err := s.updateAccount(ctx, owner.Session, "backup", accountPatch{IsAdmin: &demote}); err == nil {
		t.Fatal("committed after losing the admin lock")
	}
	if current, err := cache.Get(adminLock); err != nil || current != "new owner" || !s.IsAdmin(ctx, "backup") {
		t.Fatalf("lost admin or new lock: %v", err)
	}
	s.Audit = nil
	if _, err := s.createAccount(ctx, owner.Session, "member", "fixture password", false); err != nil {
		t.Fatal(err)
	}
	disabled := true
	if _, err := s.updateAccount(ctx, owner.Session, "member", accountPatch{Disabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if err := s.resetPassword(ctx, owner.Session, "backup", "replacement password"); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.transaction(canceled, adminLock, func(*gorm.DB) error {
		t.Fatal("cancelled request acquired the lock")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted lock request: %v", err)
	}
}

func TestCommittedAccountChangesSurviveRedisCleanupFailure(t *testing.T) {
	s, _, cache := freshAuth(t)
	ctx := t.Context()
	code, err := s.IssueSetupCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Lock ownership reads still work. Only release and digest deletion fail.
	cache.Server().SetPreHook(func(peer *server.Peer, cmd string, _ ...string) bool {
		switch cmd {
		case "EVALSHA", "EVAL", "DEL":
			peer.WriteError("ERR cleanup unavailable")
			return true
		}
		return false
	})
	const password = "long setup password"
	owner, err := s.setup(ctx, code, "owner", password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ValidateSession(ctx, owner.Token); err != nil {
		t.Fatal(err)
	}
	if !cache.Exists(setupLock) || !cache.Exists(setupCodeKey) {
		t.Fatal("expected Redis cleanup failures")
	}
	cache.FastForward(31 * time.Second)
	if _, err := s.setup(ctx, code, "other", password); !errors.Is(err, errSetupComplete) {
		t.Fatalf("setup reopened: %v", err)
	}
	if _, err := s.createAccount(ctx, owner.Session, "backup", password, true); err != nil {
		t.Fatal(err)
	}
	backup, err := s.Login(ctx, "backup", password)
	if err != nil {
		t.Fatal(err)
	}
	demote := false
	if _, err := s.updateAccount(ctx, owner.Session, "backup", accountPatch{IsAdmin: &demote}); err != nil {
		t.Fatal(err)
	}
	if !cache.Exists(adminLock) || s.IsAdmin(ctx, "backup") {
		t.Fatal("expected committed demotion and unreleased Redis lease")
	}
	if _, err := s.ValidateSession(ctx, backup.Token); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("demotion did not revoke the old session: %v", err)
	}
}

func TestUpdateAccountAuthorizationAndAudit(t *testing.T) {
	s, _, _ := freshAuth(t)
	ctx := t.Context()
	auth := s.Ports()
	code, err := auth.Setup.IssueSetupCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const password = "initial-password"
	owner, err := auth.Setup.Setup(ctx, code, "owner", password)
	if err != nil {
		t.Fatal(err)
	}
	member, err := auth.Accounts.CreateAccount(ctx, owner.Session, "member", password, false)
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.Sessions.Login(ctx, member.Username, password)
	if err != nil {
		t.Fatal(err)
	}
	var updates int
	s.Audit = func(_ context.Context, actor, action, target string) error {
		if actor != "owner" || action != "account.update" || target != "member" {
			t.Fatalf("unexpected audit %s %s %s", actor, action, target)
		}
		updates++
		return nil
	}
	for _, actor := range []*api.Session{nil, login.Session} {
		for _, name := range []string{"missing", "owner"} {
			if _, err := auth.Accounts.UpdateAccount(ctx, actor, name, api.AccountPatch{}); !errors.Is(err, errForbidden) {
				t.Fatalf("unauthorized update of %s: %v", name, err)
			}
		}
	}
	if _, err := auth.Accounts.UpdateAccount(ctx, owner.Session, "missing", api.AccountPatch{}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing account: %v", err)
	}
	disabled := false
	patch := api.AccountPatch{Disabled: &disabled}
	unchanged, err := auth.Accounts.UpdateAccount(ctx, owner.Session, member.Username, patch)
	if err != nil || unchanged.Version != member.Version || updates != 0 {
		t.Fatalf("unchanged account: version=%d audits=%d err=%v", unchanged.Version, updates, err)
	}
	if _, err := auth.Sessions.ValidateSession(ctx, login.Token); err != nil {
		t.Fatal(err)
	}
	disabled = true
	if _, err := auth.Accounts.UpdateAccount(ctx, owner.Session, member.Username, patch); err != nil || updates != 1 {
		t.Fatalf("disable account: audits=%d err=%v", updates, err)
	}
}
