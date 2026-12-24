package identity_test

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity"
	accountapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

type storage struct{ db *gorm.DB }

func (s storage) Database() *gorm.DB { return s.db }

func TestAccountMutationRequiresAudit(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	cfg := &config.Config{}
	service, err := identity.New(t.Context(), func() *config.Config { return cfg }, databasetest.Bucket(t.TempDir()), storage{db})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = service.Close(t.Context()) }()
	auth := service.Auth.Ports
	code, err := auth.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Installation.Setup(t.Context(), code, "owner", "owner-password-for-test")
	if err != nil {
		t.Fatal(err)
	}
	if actor.TenantID != service.TenantID() || actor.TenantID != database.TenantID(db) {
		t.Fatal("identity not bound to storage")
	}
	ctx := tenant.Bind(t.Context(), tenant.Principal{TenantID: actor.TenantID, Subject: actor.Username, SessionID: actor.ID})
	if _, err := auth.Accounts.CreateAccount(ctx, actor.Session, "member", "member-password-for-test", false); err != nil {
		t.Fatal(err)
	}
	user, err := auth.Sessions.Login(ctx, "member", "member-password-for-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Accounts.CreateAccount(ctx, user.Session, "another", "another-password-for-test", true); err == nil {
		t.Fatal("member changed permissions")
	}
	denied := *actor.Session
	denied.TenantID = "other"
	if _, err := auth.Accounts.CreateAccount(ctx, &denied, "another", "another-password-for-test", true); err == nil {
		t.Fatal("foreign actor granted permissions")
	}
	if err := db.Exec("CREATE TRIGGER deny_audit BEFORE INSERT ON audit_events BEGIN SELECT RAISE(ABORT,'audit unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	disabled := true
	patch := accountapi.AccountPatch{Disabled: &disabled}
	if _, err := auth.Accounts.UpdateAccount(ctx, actor.Session, "member", patch); err == nil {
		t.Fatal("unaudited disable")
	}
	if _, err := auth.Sessions.ValidateSession(ctx, user.Token); err != nil {
		t.Fatalf("session revoked despite rollback: %v", err)
	}
	if err := service.Auth.CheckMembership(t.Context(), "member"); err != nil {
		t.Fatal(err)
	}
	if err := service.Auth.CheckMembership(t.Context(), "missing"); err == nil {
		t.Fatal("accepted unknown account")
	}
	if err := db.Exec("DROP TRIGGER deny_audit").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Accounts.UpdateAccount(ctx, actor.Session, "member", patch); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Sessions.ValidateSession(ctx, user.Token); err == nil {
		t.Fatal("disabled session valid")
	}
	if err := service.Auth.CheckMembership(t.Context(), "member"); err == nil {
		t.Fatal("disabled worker retained access")
	}
	var rows []auditschema.AuditEvent
	if err := db.Order("occurred_at").Find(&rows).Error; err != nil || len(rows) != 3 {
		t.Fatalf("audit count: %d %v", len(rows), err)
	}
	for i, name := range []string{"account.bootstrap", "account.create", "account.update"} {
		row := rows[i]
		if row.Action != name || row.TenantID != actor.TenantID || row.Actor != "owner" || len(row.Payload) != 0 {
			t.Fatalf("audit mismatch: %s", name)
		}
	}
	bad := tenant.Bind(t.Context(), tenant.Principal{TenantID: "foreign", Subject: "owner"})
	if err := service.Auth.CheckMembership(bad, "owner"); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("foreign actor membership: %v", err)
	}
	if err := db.WithContext(bad).Find(&rows).Error; !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("foreign read %v", err)
	}
}
