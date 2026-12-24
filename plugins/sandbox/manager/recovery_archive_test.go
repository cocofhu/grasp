package sandboxops

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func TestRestoreValidatesBytesBeforeGuestPublish(t *testing.T) {
	ctx := t.Context()
	store, err := databasetest.NewBucket(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	a := RecoveryArchives{Store: func() objectstore.Store { return store }}
	const key = "point.tar.gz"
	put := func(text string) objectstore.Object {
		t.Helper()
		obj, err := store.Put(ctx, key, strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		return obj
	}
	const latest = "latest notes"
	obj := put(latest)
	point := sandboxrecord.RecoveryPoint{Key: key, SHA256: obj.SHA256, Size: obj.Size}
	if err := a.Verify(ctx, point); err != nil {
		t.Fatal(err)
	}
	var installed string
	publish := func(_ context.Context, r io.Reader) error {
		if installed != "" {
			return nil
		}
		b, err := io.ReadAll(r)
		installed = string(b)
		return err
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for _, wrong := range []string{"former notes", "short", latest + "x"} {
		put(wrong)
		if err := a.Restore(ctx, publish, point); err == nil || installed != "" {
			t.Fatalf("published unverified %q, err=%v", installed, err)
		}
	}
	put(latest)
	if err := a.Restore(ctx, publish, point); err != nil || installed != latest {
		t.Fatalf("retry published %q, err=%v", installed, err)
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Fatalf("temporary files %v, err=%v", files, err)
	}
}
