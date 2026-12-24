package storage

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func TestNamespaceOwnership(t *testing.T) {
	bucket, err := objectstore.NewS3(databasetest.S3Server(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := bindNamespace(ctx, bucket, "one", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing marker: %v", err)
	}
	for _, existing := range []bool{false, false, true} {
		if err := bindNamespace(ctx, bucket, "one", existing); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bucket.Put(ctx, "one/installation", strings.NewReader("grasp/two")); err != nil {
		t.Fatal(err)
	}
	for _, existing := range []bool{false, true} {
		if err := bindNamespace(ctx, bucket, "one", existing); !errors.Is(err, tenant.ErrMismatch) {
			t.Fatalf("wrong owner: %v", err)
		}
	}
	if _, err := bucket.Put(ctx, "two/unrelated", strings.NewReader("foreign")); err != nil {
		t.Fatal(err)
	}
	if err := bindNamespace(ctx, bucket, "two", false); err == nil {
		t.Fatal("adopted foreign objects")
	}
}
