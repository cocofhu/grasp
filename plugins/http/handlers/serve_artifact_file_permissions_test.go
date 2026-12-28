package handlers_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestFileZIPStreamsOriginalBytesAndRejectsMissingStorage(t *testing.T) {
	plugintest.Requires(t, "artifact")
	h := newHarness(t)
	if err := h.db.Create(&conversationschema.Conversation{ID: "binary-pack", UserID: "admin", CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	body := []byte{0, 255, 1, 0, 22, 44}
	a, err := h.artifacts.SaveFile(context.Background(), "binary-pack", "data.bin", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	pack := h.do("GET", "/api/conversations/binary-pack/artifacts/pack", nil)
	if pack.Code != 200 {
		t.Fatalf("pack=%d %s", pack.Code, pack.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(pack.Body.Bytes()), int64(pack.Body.Len()))
	if err != nil || len(z.File) != 1 {
		t.Fatalf("zip=%v err=%v", z, err)
	}
	r, err := z.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("zipped=%v err=%v", got, err)
	}
	for _, revision := range []string{"0", "-1", "nope"} {
		if res := h.do("GET", "/api/artifacts/"+a.ID+"/raw?revision="+revision, nil); res.Code != 400 {
			t.Fatalf("invalid revision=%s status=%d", revision, res.Code)
		}
	}
	var ref string
	if err = h.db.Table("artifacts").Select("content").Where("id = ?", a.ID).Row().Scan(&ref); err != nil {
		t.Fatal(err)
	}
	store, _ := filestore.FromDB(h.db)
	f, err := store.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	_, digest, err := filestore.Parse(ref)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(h.payloadRoot, "sha256", digest[:2], digest)
	_ = os.Remove(name)
	if res := h.do("GET", "/api/artifacts/"+a.ID+"/raw", nil); res.Code != 503 {
		t.Fatalf("missing object=%d %s", res.Code, res.Body)
	}
	if res := h.do("GET", "/api/conversations/binary-pack/artifacts/pack", nil); res.Code != 503 || strings.Contains(res.Body.String(), name) {
		t.Fatalf("missing ZIP member=%d %s", res.Code, res.Body)
	}
}
