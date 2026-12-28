package turnqueue

import (
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// The previous expectation clears the entire grant. Only then may this
// statement retire the owner and retain the unresolved portion of the FIFO.
type retirementActions struct {
	before, retained string
	writeErr         error
}

func (f *platformFixture) expectRetiredActions(a retirementActions) {
	const resolved = `UPDATE "chat_executions" SET "action_state"=$1,"claim"=$2,"expires_at"=$3,"turn_id"=$4 WHERE session_id = $5`
	const pending = `UPDATE "chat_executions" SET "action_state"=$1,"claim"=$2,"expires_at"=$3,"review_id"=$4,"turn_id"=$5 WHERE session_id = $6`
	var update *sqlmock.ExpectedExec
	if a.retained == "" {
		update = f.sql.ExpectExec("^"+regexp.QuoteMeta(resolved)+"$").WithArgs("", nil, 0, "", "session")
	} else {
		update = f.sql.ExpectExec("^"+regexp.QuoteMeta(pending)+"$").WithArgs(a.retained, nil, 0, "turn", "", "session")
	}
	if a.writeErr != nil {
		update.WillReturnError(a.writeErr)
		return
	}
	update.WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestPlatformRetirementWithActions(t *testing.T) {
	const known = `{"calls":[{"callId":"done","kind":"write","receipt":{"id":9007199254740993}}]}`
	const mixed = `{"calls":[{"callId":"done","kind":"write","receipt":{"id":9007199254740993}},{"callId":"original","kind":"write"}]}`
	const retained = `{"calls":[{"callId":"original","kind":"write"}],"waiters":["B","C"]}`
	revokeErr := errors.New("grant cleanup failed")
	checkpointErr := errors.New("action state update failed")
	for _, tc := range []struct {
		name     string
		actions  retirementActions
		grantErr error
	}{
		{"known", retirementActions{before: known}, nil},
		{"missing", retirementActions{before: mixed, retained: retained}, nil},
		{"cannot clear grant", retirementActions{before: mixed, retained: retained}, revokeErr},
		{"cannot save review", retirementActions{before: mixed, retained: retained, writeErr: checkpointErr}, nil},
		{"cannot clear results", retirementActions{before: known, writeErr: checkpointErr}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPlatformFixture(t)
			store := NewPendingStore(f.db)
			store.owner.Store(&executionToken{key: "session", claim: "owner", epoch: 2})
			before := []turnqueueschema.ChatPendingTurn{{ID: "turn", Started: true, Payload: []byte(`{"Claim":"owner"}`)}, {ID: "B", Position: 1}, {ID: "C", Position: 2}}
			after := []PendingTurn{{ID: "B"}, {ID: "C"}}
			f.expectRetirement(t, false, tc.grantErr, tc.actions)
			err := f.db.Transaction(func(tx *gorm.DB) error {
				epoch, err := store.transitionExecution(tx, "session", before, after, false)
				if err == nil && epoch != 0 {
					t.Error("retired turn still active")
				}
				return err
			})
			want := tc.grantErr
			if want == nil {
				want = tc.actions.writeErr
			}
			if !errors.Is(err, want) {
				t.Fatalf("retire: %v, want %v", err, want)
			}
		})
	}
}
