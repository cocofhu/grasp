// Package workspace owns workspace configuration, settings and variable rules.
package workspace

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
	"github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspace/internal/store"
	"gorm.io/gorm"
)

const TokenPricingSettingKey = store.TokenPricingSettingKey

type Service struct {
	store  store.Store
	ledger ledgerapi.Reader
}

var _ api.Service = (*Service)(nil)

func New(db *gorm.DB) *Service {
	return &Service{store: store.New(db), ledger: tokenledger.ReaderFor(db)}
}

func (s *Service) Workspace() (api.Profile, error) {
	if s == nil || !s.store.Configured() {
		return api.Profile{}, api.ErrWorkspaceMissing
	}
	row, err := s.store.ReadWorkspace()
	if err != nil {
		return api.Profile{}, err
	}
	return profile(row), nil
}

func (s *Service) Update(patch api.WorkspacePatch) (api.Profile, error) {
	row, err := s.store.ReadWorkspace()
	if err != nil {
		return api.Profile{}, err
	}
	if patch.Name != nil {
		name := strings.TrimSpace(*patch.Name)
		if name == "" {
			return api.Profile{}, api.ErrEmptyWorkspaceName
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
	if err := s.store.SaveWorkspace(&row); err != nil {
		return api.Profile{}, err
	}
	return profile(row), nil
}

func profile(row models.Workspace) api.Profile {
	return api.Profile{
		ID: row.ID, Name: row.Name, Description: row.Description,
		UnknownModelDisplayName: row.UnknownModelDisplayName,
		CreatedAt:               row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// TokenBreakdown sums all usage and the subtotal attributed to workflows.
func (s *Service) TokenBreakdown() api.TokenBreakdown {
	rows, _ := s.ledger.SourceTotals(s.store.Context())
	var out api.TokenBreakdown
	for _, row := range rows {
		// Unknown sources have historically been attributed to Workflow.
		if row.Source != ledgerapi.SourceSolo {
			if out.Workflow == nil {
				out.Workflow = new(int64)
			}
			*out.Workflow += row.Total
		}
		if out.Total == nil {
			out.Total = new(int64)
		}
		*out.Total += row.Total
	}
	return out
}

// ReadTokenPricingSetting returns the raw pricing setting and its last write time.
func (s *Service) ReadTokenPricingSetting() (string, time.Time, bool) {
	return s.store.ReadTokenPricingSetting()
}

// SaveTokenPricingSetting persists the price table encoded by Reporting.
func (s *Service) SaveTokenPricingSetting(value string) error {
	return s.store.SaveSetting(TokenPricingSettingKey, value)
}
