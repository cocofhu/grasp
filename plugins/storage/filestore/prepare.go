package filestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

type preparedKey struct{ encoding string }
type preparedBytes struct {
	archive string
	store   *Store
	refs    map[[sha256.Size]byte]string
}

// PrepareBytes uploads a batch before its SQL transaction. The filebytes
// serializer accepts a staged reference only for this exact store, digest and
// operation. Untrusted byte strings that look like file references remain data.
func (s *Store) PrepareBytes(ctx context.Context, bodies [][]byte) (context.Context, error) {
	return s.prepare(ctx, Bytes, bodies)
}

// PrepareFields stages filetext and filejson values before acquiring SQL
// locks. Only the exact serialized content can reuse a staged reference.
func (s *Store) PrepareFields(ctx context.Context, text string, fields ...any) (context.Context, error) {
	var bodies [][]byte
	for _, field := range fields {
		data, err := json.Marshal(field)
		if err != nil {
			return nil, err
		}
		if string(data) != jsonNull {
			bodies = append(bodies, data)
		}
	}
	ctx, err := s.prepare(ctx, Text, [][]byte{[]byte(text)})
	if err != nil || len(bodies) == 0 {
		return ctx, err
	}
	return s.prepare(ctx, JSON, bodies)
}

func (s *Store) prepare(ctx context.Context, encoding string, bodies [][]byte) (context.Context, error) {
	stage := &preparedBytes{archive: api.ArchiveID(ctx), store: s, refs: make(map[[sha256.Size]byte]string)}
	for _, body := range bodies {
		if len(body) == 0 {
			continue
		}
		digest := sha256.Sum256(body)
		if _, ok := stage.refs[digest]; ok {
			continue
		}
		ref, _, err := s.Put(ctx, bytes.NewReader(body), encoding)
		if err != nil {
			return nil, err
		}
		stage.refs[digest] = ref
	}
	return context.WithValue(ctx, preparedKey{encoding}, stage), nil
}

// Only reuse objects staged by this store for the current archive.
func (s *Store) preparedRef(ctx context.Context, encoding string, body []byte) (string, bool) {
	stage, _ := ctx.Value(preparedKey{encoding}).(*preparedBytes)
	if stage == nil || stage.store != s || stage.archive != api.ArchiveID(ctx) {
		return "", false
	}
	ref, ok := stage.refs[sha256.Sum256(body)]
	return ref, ok
}
