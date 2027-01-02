package turnqueue

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

func TestIndependentPreparationLeases(t *testing.T) {
	db := databasetest.Temporary(t)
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
	db := databasetest.Temporary(t)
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
	db := databasetest.Temporary(t)
	sender := NewPendingStore(db).Claims()
	// Simulate a lease expiring between allocation and publication.
	restore := databasetest.Trigger(t, db, "expire_transfer", "AFTER INSERT", "chat_reservations", "UPDATE chat_reservations SET expires_at = 0 WHERE id = NEW.id; RETURN NULL")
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
	restore()
	id, release, err = sender.StageTransfer(t.Context(), []byte("transfer"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if body, err := sender.ReadTransfer(t.Context(), id); err != nil || string(body) != "transfer" {
		t.Fatalf("retry: %q %v", body, err)
	}
}

// A failed release must leave the archive readable while peers still see a
// live reservation. Once expired, a peer can retire both the row and bytes.
func TestTransferReleaseWaitsForDurableExpiry(t *testing.T) {
	db := databasetest.Temporary(t)
	sender, peer := NewPendingStore(db).Claims(), NewPendingStore(db).Claims()
	ctx := t.Context()
	id, release, err := sender.StageTransfer(ctx, []byte("pending"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	ref, err := peer.transfer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	restore := databasetest.Trigger(t, db, "block_expiry", "BEFORE UPDATE OF expires_at", "chat_reservations", "IF NEW.expires_at = 0 THEN RAISE EXCEPTION 'storage unavailable'; END IF; RETURN NEW")
	release()
	if body, err := peer.ReadTransfer(ctx, id); err != nil || string(body) != "pending" {
		t.Fatalf("live transfer became unreadable: %q %v", body, err)
	}
	restore()
	if err := db.Model(&turnqueueschema.ChatReservation{}).Where("id = ?", id).UpdateColumn("expires_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := peer.SweepTransfers(); err != nil {
		t.Fatal(err)
	}
	if active, err := peer.TransferActive(id); err != nil || active {
		t.Fatalf("retired reservation: active=%v err=%v", active, err)
	}
	if _, err := peer.files.Read(ctx, ref); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("archive retained after recovery: %v", err)
	}
}
