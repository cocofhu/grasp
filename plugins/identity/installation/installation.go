// Package installation owns installation configuration, settings and variable rules.
package installation

import (
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	ledgerqueries "github.com/cocofhu/grasp/plugins/identity/usage/api/queries"
)

type Service struct {
	store  store.Store
	ledger ledgerapi.Reader
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB) *Service {
	return &Service{store: store.New(db), ledger: ledgerqueries.ReaderFor(db)}
}

func (s *Service) Installation() (api.Profile, error) {
	if s == nil || !s.store.Configured() {
		return api.Profile{}, api.ErrInstallationMissing
	}
	row, err := s.store.ReadInstallation()
	if err != nil {
		return api.Profile{}, err
	}
	return profile(row), nil
}

func (s *Service) Update(patch api.InstallationPatch) (api.Profile, error) {
	row, err := s.store.ReadInstallation()
	if err != nil {
		return api.Profile{}, err
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return api.Profile{}, api.ErrEmptyInstallationName
		}
		row.Name = name
	}
	if patch.Description != nil {
		row.Description = *patch.Description
	}
	if patch.UnknownModelDisplayName != nil {
		normalized, err := NormalizeUnknownModelDisplayName(*patch.UnknownModelDisplayName)
		if err != nil {
			return api.Profile{}, err
		}
		row.UnknownModelDisplayName = normalized
	}
	row.UpdatedAt = time.Now()
	if err := s.store.SaveInstallation(&row); err != nil {
		return api.Profile{}, err
	}
	return profile(row), nil
}

func profile(row installationschema.InstallationProfile) api.Profile {
	return api.Profile{
		ID: row.ID, Name: row.Name, Description: row.Description,
		UnknownModelDisplayName: row.UnknownModelDisplayName,
		CreatedAt:               row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// TokenBreakdown sums all usage.
func (s *Service) TokenBreakdown() api.TokenBreakdown {
	rows, _ := s.ledger.SourceTotals(s.store.Context())
	var out api.TokenBreakdown
	for _, row := range rows {
		if out.Total == nil {
			out.Total = new(int64)
		}
		*out.Total += row.Total
	}
	return out
}
