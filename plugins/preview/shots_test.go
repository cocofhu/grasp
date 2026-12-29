package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

type shotRuntime struct {
	Runtime
	calls atomic.Int32
	wait  chan struct{}
}

func (rt *shotRuntime) ConnectionID(string) (string, error) { return "", errShot }
func (rt *shotRuntime) ExecScript(ctx context.Context, _ string, _ time.Duration, _, _ string) (string, error) {
	rt.calls.Add(1)
	select {
	case <-rt.wait:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	var images [][]byte
	for _, w := range shotSizes {
		b := make([]byte, 30)
		copy(b, "RIFF")
		binary.LittleEndian.PutUint32(b[4:], 22)
		copy(b[8:], "WEBPVP8X")
		binary.LittleEndian.PutUint16(b[24:], uint16(w-1))
		binary.LittleEndian.PutUint16(b[27:], uint16(w*9/16-1))
		images = append(images, b)
	}
	out, _ := json.Marshal(images)
	return string(out), nil
}

type testImages struct{ live atomic.Int32 }

func (b *testImages) Put(context.Context, io.Reader, blob.Meta) (blob.Ref, error) {
	b.live.Add(1)
	return blob.MakeRef(uuid.NewString()), nil
}
func (b *testImages) Open(context.Context, blob.Ref) (io.ReadCloser, blob.Meta, error) {
	return io.NopCloser(bytes.NewReader([]byte("stored"))), blob.Meta{}, nil
}
func (b *testImages) Delete(context.Context, blob.Ref) error { b.live.Add(-1); return nil }

func TestShotOwnershipAndReplacement(t *testing.T) {
	ctx := t.Context()
	db, err := gorm.Open(sqlite.Open(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	defer func() { _ = pool.Close() }()
	if err := db.AutoMigrate(previewschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	rt := &shotRuntime{wait: make(chan struct{})}
	files := &testImages{}
	node := func() *Service {
		s := New(db, rt, Options{Allocation: func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
			return conversationapi.ChatBinding{ProjectID: "p"}, &sandboxrecord.Resident{Name: "box", Status: sandboxstate.SandboxStatusRunning}
		}})
		s.blobs = files
		s.shots = make(chan struct{}, 1)
		s.background = ctx
		return s
	}
	a, b := node(), node()
	rec := previewtypes.PreviewPort{SessionID: "s", ProxyURL: "/preview/s/3000/a?q=1", Port: 3000, SandboxName: "box"}
	if err := a.ReplacePreview(ctx, rec); err != nil {
		t.Fatal(err)
	}
	active, err := b.ActivePreview("s")
	if err != nil {
		t.Fatal(err)
	}
	id := active.RegistrationID
	if err := b.ChangeShot(ctx, "s", id, true); err != nil {
		t.Fatal(err)
	}
	close(rt.wait)
	await := func(ok func() bool) {
		t.Helper()
		for range 200 {
			if ok() {
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatal("shot timed out")
	}
	await(func() bool { return !a.Thumbnail(ctx, id).Pending })
	version := a.Thumbnail(ctx, id).Version
	if version == "" || rt.calls.Load() != 1 || files.live.Load() != 3 {
		t.Fatal(version, rt.calls.Load(), files.live.Load())
	}
	if _, err := b.ReadShot(ctx, "s", id, version, 1280); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReadShot(ctx, "other", id, version, 640); err == nil {
		t.Fatal("read across chats")
	}
	if err := b.ChangeShot(ctx, "s", id, true); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return b.Thumbnail(ctx, id).Version != version && files.live.Load() == 3 })
	if err := a.SetAutoShots(ctx, "p", false); err != nil {
		t.Fatal(err)
	}
	if files.live.Load() != 0 {
		t.Fatal("old files retained")
	}
	if err := b.ChangeShot(ctx, "s", id, true); err == nil {
		t.Fatal("disabled screenshot")
	}
	if err := a.ReplacePreview(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if err := b.ChangeShot(ctx, "s", id, true); err == nil {
		t.Fatal("accepted obsolete registration")
	}
}
