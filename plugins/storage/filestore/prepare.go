package filestore

import (
	"bytes"
	"context"
	"crypto/sha256"

	"github.com/cocofhu/grasp/plugins/storage/filestore/api"
)

type preparedKey struct{}
type preparedBytes struct {
	archive string
	store   *Store
	refs    map[[sha256.Size]byte]string
}

// PrepareBytes uploads a batch before its SQL transaction. The filebytes
// serializer accepts a staged reference only for this exact store, digest and
// operation. Untrusted byte strings that look like file references remain data.
func (s *Store) PrepareBytes(ctx context.Context, bodies [][]byte) (context.Context, error) {
	stage := &preparedBytes{archive: api.ArchiveID(ctx), store: s, refs: make(map[[sha256.Size]byte]string)}
	for _, body := range bodies {
		if len(body) == 0 {
			continue
		}
		digest := sha256.Sum256(body)
		if _, ok := stage.refs[digest]; ok {
			continue
		}
		ref, _, err := s.Put(ctx, bytes.NewReader(body), Bytes)
		if err != nil {
			return nil, err
		}
		stage.refs[digest] = ref
	}
	return context.WithValue(ctx, preparedKey{}, stage), nil
}

// Only reuse objects staged by this store for the current archive.
func (s *Store) preparedByteRef(ctx context.Context, body []byte) (string, bool) {
	stage, _ := ctx.Value(preparedKey{}).(*preparedBytes)
	if stage == nil || stage.store != s || stage.archive != api.ArchiveID(ctx) {
		return "", false
	}
	ref, ok := stage.refs[sha256.Sum256(body)]
	return ref, ok
}
