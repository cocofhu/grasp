// Package installationtest provides test doubles for Installation consumers.
package installationtest

import (
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
)

// ProfileReader returns a stable fixture through the Installation read contract.
type ProfileReader struct {
	Profile *api.Profile
}

func (r ProfileReader) Installation() (api.Profile, error) {
	if r.Profile == nil {
		return api.Profile{}, api.ErrInstallationMissing
	}
	return *r.Profile, nil
}

// CheckProfileReader checks the same profile lookup for the storage-backed service and fake.
func CheckProfileReader(t *testing.T, newReader func(*testing.T, *api.Profile) api.ProfileReader) {
	t.Helper()
	t.Run("initialized", func(t *testing.T) {
		at := time.Date(2026, time.August, 10, 12, 0, 0, 0, time.UTC)
		want := api.Profile{
			ID: "default", Name: "Studio", Description: "Build", UnknownModelDisplayName: "Other",
			CreatedAt: at, UpdatedAt: at.Add(time.Hour),
		}
		got, err := newReader(t, &want).Installation()
		if err != nil || got.ID != want.ID || got.Name != want.Name || got.Description != want.Description ||
			got.UnknownModelDisplayName != want.UnknownModelDisplayName || !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
			t.Fatalf("profile = %+v, %v, want %+v", got, err, want)
		}
	})
	t.Run("uninitialized", func(t *testing.T) {
		got, err := newReader(t, nil).Installation()
		if !errors.Is(err, api.ErrInstallationMissing) || got != (api.Profile{}) {
			t.Fatalf("missing profile = %+v, %v", got, err)
		}
	})
}
