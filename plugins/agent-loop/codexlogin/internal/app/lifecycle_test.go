package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/codexlogintest"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
)

func TestCodexCredentialEditDuringRenewal(t *testing.T) {
	for _, edit := range []string{"alias", "relogin", "clear"} {
		t.Run(edit, func(t *testing.T) {
			checkCodexCredentialEditDuringRenewal(t, edit)
		})
	}
}

func checkCodexCredentialEditDuringRenewal(t *testing.T, edit string) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	loaded, release := make(chan struct{}), make(chan struct{})
	var blocked atomic.Bool
	if err := fx.db.Callback().Update().Before("gorm:begin_transaction").Register("test:pause_credential_edit", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*credentialtest.Record); ok && row.ID == fx.id && !blocked.Swap(true) {
			close(loaded)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fx.db.Callback().Update().Remove("test:pause_credential_edit") }()
	input := credentialapi.CredentialInput{Name: "Renamed Codex"}
	if edit == "relogin" {
		input.Value = credentialtest.CodexLogin(t, credentialtest.CodexAccess(42, time.Now().Add(240*time.Hour)), "rt-user")
	} else if edit == "clear" {
		input.Clear = true
	}
	done := make(chan error, 1)
	go func() { _, err := fx.creds.Update(fx.id, input); done <- err }()
	<-loaded
	_, _, refreshErr := fx.m.ForceRefresh(context.Background(), fx.id, "")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if refreshErr != nil {
		t.Fatal(refreshErr)
	}
	fx.m.bg.Wait()
	view, err := fx.creds.Get(fx.id)
	if err != nil || view.Name != input.Name {
		t.Fatalf("metadata edit lost: %+v %v", view, err)
	}
	if edit == "clear" {
		if view.Configured || view.SecretRevision != 3 {
			t.Fatalf("clear lost: %+v", view)
		}
		return
	}
	wantToken, wantRevision := "rt-1", uint64(2)
	if edit == "relogin" {
		wantToken, wantRevision = "rt-user", 3
	}
	if token := fx.stored(t).RefreshToken(); token != wantToken || view.SecretRevision != wantRevision {
		t.Fatalf("edit restored an old token/revision: token=%s revision=%d", token, view.SecretRevision)
	}
}

func TestCodexLoginManagerStopDrainsRenewal(t *testing.T) {
	for _, caller := range []string{"scheduler", "cancelled caller"} {
		t.Run(caller, func(t *testing.T) {
			fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(time.Hour)))
			entered, release := make(chan struct{}), make(chan struct{})
			fx.api.Set(func(f *codexlogintest.TokenReply) { f.BeforeReply = func() { close(entered); <-release } })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if caller == "scheduler" {
				fx.m.Start(ctx)
			} else {
				done := make(chan error, 1)
				go func() { _, _, err := fx.m.ForceRefresh(ctx, fx.id, ""); done <- err }()
				<-entered
				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			if caller == "scheduler" {
				<-entered
			}
			stopped := make(chan struct{})
			go func() { fx.m.Stop(); close(stopped) }()
			early := false
			select {
			case <-stopped:
				early = true
			case <-time.After(30 * time.Millisecond):
			}
			close(release)
			<-stopped
			if early || fx.stored(t).RefreshToken() != "rt-1" {
				t.Fatal("shutdown did not wait for the rotated token to be saved")
			}
			if _, _, err := fx.m.ForceRefresh(context.Background(), fx.id, ""); !errors.Is(err, context.Canceled) {
				t.Fatalf("a stopped manager admitted a renewal: %v", err)
			}
			fx.m.Tick(context.Background())
			fx.m.Start(context.Background())
			if fx.api.Calls() != 1 {
				t.Fatal("shutdown admitted another refresh request")
			}
		})
	}
}

func TestCodexLoginManagerStopStoresPendingRenewal(t *testing.T) {
	fx := newCodexMgrFixture(t, credentialtest.CodexAccess(0, time.Now().Add(240*time.Hour)))
	fx.setUnsaved(t, credentialtest.CodexAccess(7, time.Now().Add(240*time.Hour)), "rt-7")
	fx.m.Stop()
	if token := fx.stored(t).RefreshToken(); token != "rt-7" || fx.api.Calls() != 0 {
		t.Fatal("shutdown did not save the pending token without rotating again")
	}
}
