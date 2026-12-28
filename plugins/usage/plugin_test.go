package usage_test

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/usage"
)

func TestUsageRegistrationOwnsOneRecorder(t *testing.T) {
	in := usage.Inputs{DB: databasetest.TemporarySQLite(t)}
	if _, release, err := registry.Open(t.Context(), nil, "usage", true, in, usage.Register); err == nil || release != nil {
		t.Fatalf("missing journal should fail before acquiring resources: %v", err)
	}
	in.Bucket = databasetest.Bucket(t.TempDir())
	out, release, err := registry.Open(t.Context(), nil, "usage", true, in, usage.Register)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(t.Context()); err != nil {
			t.Error(err)
		}
	}()
	if out.Reporter == nil {
		t.Fatal("missing usage reporter")
	}
	if _, stop, err := registry.Open(t.Context(), nil, "usage", true, in, usage.Register); !errors.Is(err, gorm.ErrRegistered) || stop != nil {
		t.Fatalf("second registration should fail before starting another recorder: %v", err)
	}
}
