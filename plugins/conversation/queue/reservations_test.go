package turnqueue

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestIndependentPreparationLeases(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sender, peer := NewPendingStore(db).Claims(), NewPendingStore(db).Claims()
	for _, owner := range []*Reservations{sender, peer} {
		release, err := owner.HoldPreparation("request")
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if owner == peer {
			release()
			release()
		}
		if held, err := peer.Preparing("request"); err != nil || !held {
			t.Fatalf("lost another holder: %v %v", held, err)
		}
	}
	if err := db.Model(&turnqueueschema.ChatReservation{}).Where("request_key = ?", requestKey("request")).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if held, err := peer.Preparing("request"); err != nil || held {
		t.Fatalf("expired holder: %v %v", held, err)
	}
	if err := peer.SweepTransfers(); err != nil {
		t.Fatal(err)
	}
}

func TestSweepRetiresOnlyExpiredTransfers(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sender, peer := NewPendingStore(db).Claims(), NewPendingStore(db).Claims()
	ctx := t.Context()
	stage := func() string {
		id, release, err := sender.StageTransfer(ctx, []byte("same contents"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return id
	}
	expired, live := stage(), stage()
	ref, err := peer.transfer(ctx, expired)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&turnqueueschema.ChatReservation{}).Where("id = ?", expired).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := peer.ReadTransfer(ctx, expired); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("accepted expired transfer: %v", err)
	}
	for range 2 {
		if err := peer.SweepTransfers(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := peer.files.Read(ctx, ref); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expired bytes retained: %v", err)
	}
	if got, err := peer.ReadTransfer(ctx, live); err != nil || string(got) != "same contents" {
		t.Fatalf("lost live transfer: %q %v", got, err)
	}
}

func TestTransferLosingReservationBeforePublication(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	sender := NewPendingStore(db).Claims()
	// Simulate a lease expiring between allocation and publication.
	if err := db.Exec("CREATE TRIGGER expire_transfer AFTER INSERT ON chat_reservations BEGIN UPDATE chat_reservations SET expires_at=0 WHERE id=NEW.id; END").Error; err != nil {
		t.Fatal(err)
	}
	id, release, err := sender.StageTransfer(t.Context(), []byte("transfer"))
	if release != nil {
		t.Cleanup(release)
	}
	if !errors.Is(err, ErrQueueReplaced) || id != "" || release != nil {
		t.Fatalf("published an expired transfer: %q %v", id, err)
	}
	var count int64
	if err := db.Model(&turnqueueschema.ChatReservation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("reservations: %d %v", count, err)
	}
	if err := db.Exec("DROP TRIGGER expire_transfer").Error; err != nil {
		t.Fatal(err)
	}
	id, release, err = sender.StageTransfer(t.Context(), []byte("transfer"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if body, err := sender.ReadTransfer(t.Context(), id); err != nil || string(body) != "transfer" {
		t.Fatalf("retry: %q %v", body, err)
	}
}
