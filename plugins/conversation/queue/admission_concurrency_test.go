package turnqueue

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestConcurrentFirstAdmissions(t *testing.T) {
	testQueueStores(t, func(t *testing.T, db *gorm.DB) {
		for _, shared := range []bool{false, true} {
			t.Run(fmt.Sprintf("shared=%v", shared), func(t *testing.T) { raceAdmissions(t, db, shared) })
		}
	})
}

func raceAdmissions(t *testing.T, db *gorm.DB, shared bool) {
	t.Helper()
	const workers = 12
	begin := make(chan struct{})
	results := make(chan error, workers)
	for i := range workers {
		go func() {
			<-begin
			id := fmt.Sprintf("first-%v-%d", shared, i)
			first := PendingTurn{ID: id, RequestID: id, Payload: []byte(fmt.Sprintf(`{"ID":%q}`, id))}
			if shared {
				results <- NewPendingStore(db).Fenced().Save("one", []PendingTurn{first})
				return
			}
			results <- db.Transaction(func(tx *gorm.DB) error {
				return NewPendingStore(db).SaveFirst(database.WithTx(t.Context(), tx), id, first)
			})
		}()
	}
	close(begin)
	var won int
	for range workers {
		if err := <-results; err == nil {
			won++
		} else if !shared || !errors.Is(err, ErrQueueReplaced) {
			t.Errorf("first admission: %v", err)
		}
	}
	if shared && won != 1 || !shared && won != workers {
		t.Fatalf("%d admissions accepted", won)
	}
}
