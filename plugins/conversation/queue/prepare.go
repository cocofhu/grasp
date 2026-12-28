package turnqueue

import (
	"bytes"
	"context"
	"errors"

	"golang.org/x/sync/errgroup"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

// Read and verify immutable objects without holding the FIFO or a connection
// from its pool. Recheck all references in the transaction before using them.
func (p *PendingStore) prepareEdit(key string, after []PendingTurn) (context.Context, map[string]PendingTurn, error) {
	ctx := p.db.Statement.Context
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return nil, nil, err
	}
	before, err := p.ReadQueue(ctx, key, true)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]PendingTurn, len(before))
	for _, row := range before {
		byID[row.ID] = row
	}
	var changed [][]byte
	for i, row := range after {
		if row.admission != nil {
			text, fields := row.admission.AdmissionFields()
			after[i].admission = nil
			ctx, err = store.PrepareFields(ctx, text, fields...)
			if err != nil {
				return nil, nil, err
			}
		}
		if old, ok := byID[row.ID]; !ok || !bytes.Equal(old.Payload, row.Payload) {
			changed = append(changed, row.Payload)
		}
	}
	ctx, err = store.PrepareBytes(ctx, changed)
	return ctx, byID, err
}

// Only a matching content reference can supply bytes to a locked row.
// Concurrent position and activation changes still go through normal fences.
func restorePrepared(rows []turnqueueschema.ChatPendingTurn, before map[string]PendingTurn) bool {
	for i, row := range rows {
		snapshot, ok := before[row.ID]
		if !ok || row.PayloadRef != snapshot.PayloadRef {
			return false
		}
		rows[i].Payload = snapshot.Payload
	}
	return true
}

// Release the SQL cursor before starting network I/O. Read repeated references
// once and bound parallel GETs independently of the number of waiters.
func (p *PendingStore) loadPayloads(ctx context.Context, turns []PendingTurn) error {
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return err
	}
	index := make(map[string][]int)
	for i, turn := range turns {
		if turn.PayloadRef == "" {
			continue
		}
		encoding, _, err := filestore.Parse(turn.PayloadRef)
		if err != nil || encoding != filestore.Bytes {
			return errors.New("invalid pending turn reference")
		}
		index[turn.PayloadRef] = append(index[turn.PayloadRef], i)
	}
	group, readCtx := errgroup.WithContext(ctx)
	group.SetLimit(6)
	for ref, indexes := range index {
		if readCtx.Err() != nil {
			break
		}
		group.Go(func() error {
			body, err := store.Read(readCtx, ref)
			if err != nil {
				return err
			}
			turns[indexes[0]].Payload = body
			for _, i := range indexes[1:] {
				turns[i].Payload = bytes.Clone(body)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	return ctx.Err()
}
