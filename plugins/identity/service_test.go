package identity_test

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity"
	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	accountapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	"github.com/cocofhu/grasp/plugins/storage/principal"
)

type storage struct{ db *gorm.DB }

func (s storage) Database() *gorm.DB { return s.db }

func TestAccountMutationRequiresAudit(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	cfg := &config.Config{}
	client, err := accounts.OpenRedis(t.Context(), "redis://"+miniredis.RunT(t).Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	service := identity.New(func() *config.Config { return cfg }, storage{db}, client)
	auth := service.Auth.Ports
	code, err := auth.Setup.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Setup.Setup(t.Context(), code, "owner", "owner-password-for-test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := principal.Bind(t.Context(), actor.Username)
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
	denied.ID = "unknown"
	if _, err := auth.Accounts.CreateAccount(ctx, &denied, "another", "another-password-for-test", true); err == nil {
		t.Fatal("unknown session granted permissions")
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
		if row.Action != name || row.Actor != "owner" || len(row.Payload) != 0 {
			t.Fatalf("audit mismatch: %s", name)
		}
	}
}
