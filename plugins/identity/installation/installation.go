// Package installation manages the installation profile and platform settings.
package installation

import (
	"strings"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	ledgerapi "github.com/cocofhu/grasp/plugins/usage/api"
	ledgerqueries "github.com/cocofhu/grasp/plugins/usage/api/queries"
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
	return s.store.ReadInstallation()
}

func (s *Service) Update(patch api.InstallationPatch) (api.Profile, error) {
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return api.Profile{}, api.ErrEmptyInstallationName
		}
		patch.Name = &name
	}
	if patch.UnknownModelDisplayName != nil {
		normalized, err := NormalizeUnknownModelDisplayName(*patch.UnknownModelDisplayName)
		if err != nil {
			return api.Profile{}, err
		}
		patch.UnknownModelDisplayName = &normalized
	}
	err := s.store.SettingsTransaction(func(tx store.Store) error {
		if _, err := tx.ReadInstallation(); err != nil {
			return err
		}
		if patch.Name != nil {
			if err := tx.SaveSetting(installationschema.KeySystemName, *patch.Name); err != nil {
				return err
			}
		}
		if patch.Description != nil {
			if err := tx.SaveSetting(installationschema.KeySystemDescription, *patch.Description); err != nil {
				return err
			}
		}
		if patch.UnknownModelDisplayName != nil {
			return tx.SaveSetting(installationschema.KeyUnknownModelDisplayName, *patch.UnknownModelDisplayName)
		}
		return nil
	})
	if err != nil {
		return api.Profile{}, err
	}
	return s.Installation()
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
