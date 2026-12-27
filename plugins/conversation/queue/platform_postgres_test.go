package turnqueue

import (
	"bytes"
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestPlatformRenewalAndRetirementPostgres(t *testing.T) {
	cfg := config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: databasetest.PostgresDSN(t)}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	now, err := databaseMillis(db)
	if err != nil {
		t.Fatal(err)
	}
	claim := "fixture-claim"
	row := turnqueueschema.ChatExecution{
		SessionID: "session", TurnID: "turn", Claim: &claim, Epoch: 2, Cursor: 7, ExpiresAt: now + leaseDuration.Milliseconds(),
		PlatformGrant: turnqueueschema.PlatformGrant{
			PlatformDigest: bytes.Repeat([]byte{1}, 32), PlatformExpiresAt: now + 10000,
			PlatformBinding: &PlatformBinding{Target: PlatformTarget{TurnID: "turn"}},
		},
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	read := func() turnqueueschema.ChatExecution {
		t.Helper()
		var got turnqueueschema.ChatExecution
		if err := execution(db, row.SessionID).Take(&got).Error; err != nil {
			t.Fatal(err)
		}
		return got
	}
	if err := renewLease(db, row.SessionID, claim, 1); !errors.Is(err, ErrQueueReplaced) || read().PlatformExpiresAt != row.PlatformExpiresAt {
		t.Fatal("superseded owner renewed a platform grant")
	}
	renew := func() turnqueueschema.ChatExecution {
		t.Helper()
		if err := renewLease(db, row.SessionID, claim, row.Epoch); err != nil {
			t.Fatal(err)
		}
		return read()
	}
	live := renew()
	if live.PlatformExpiresAt < now+platformLifetime.Milliseconds() || !bytes.Equal(live.PlatformDigest, row.PlatformDigest) {
		t.Fatal("heartbeat did not extend the same grant")
	}
	abort := errors.New("rollback transcript")
	err = db.Transaction(func(tx *gorm.DB) error {
		j := journal{key: row.SessionID}
		owner := &executionToken{key: row.SessionID, claim: claim, epoch: row.Epoch}
		frame, err := j.lockExecution(tx, owner, KeepAppend)
		if err != nil {
			return err
		}
		if frame.SessionID != row.SessionID || frame.TurnID != row.TurnID || frame.Epoch != row.Epoch || frame.Cursor != row.Cursor {
			return errors.New("incomplete frame cursor")
		}
		if frame.PlatformBinding != nil || frame.PlatformDigest != nil || frame.PlatformExpiresAt != 0 {
			return errors.New("journal loaded a platform grant")
		}
		if err := revokePlatform(tx, row.SessionID, row.TurnID); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) || !bytes.Equal(read().PlatformDigest, row.PlatformDigest) {
		t.Fatal("retirement escaped a rolled back transaction")
	}
	if err := execution(db, row.SessionID).UpdateColumn("platform_expires_at", now).Error; err != nil {
		t.Fatal(err)
	}
	if renew().PlatformExpiresAt != now {
		t.Fatal("heartbeat revived an expired grant")
	}
	if err := revokePlatform(db, row.SessionID, row.TurnID); err != nil {
		t.Fatal(err)
	}
	if got := renew(); got.PlatformExpiresAt != 0 || len(got.PlatformDigest) != 0 || got.PlatformBinding == nil {
		t.Fatal("heartbeat restored access after retirement")
	}
}
