package installation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
)

type usageTotals struct {
	ledgerapi.Reader
	rows []ledgerapi.SourceTotal
}

func (u usageTotals) SourceTotals(context.Context) ([]ledgerapi.SourceTotal, error) {
	return u.rows, nil
}

func TestInstallationTotalsDistinguishAbsentAndReportedUsage(t *testing.T) {
	var absent *Service
	if _, err := absent.Installation(); !errors.Is(err, api.ErrInstallationMissing) {
		t.Fatalf("absent installation: %v", err)
	}
	s := New(databasetest.TemporarySQLite(t))
	s.ledger = usageTotals{}
	if got := s.TokenBreakdown(); got.Total != nil {
		t.Fatalf("missing usage: %+v", got)
	}
	s.ledger = usageTotals{rows: []ledgerapi.SourceTotal{{Total: 9}, {Total: 13}}}
	if got := s.TokenBreakdown(); got.Total == nil || *got.Total != 22 {
		t.Fatalf("sum: %+v", got)
	}
}

func TestInstallationRejectsUnknownSettingAndLongSubtitle(t *testing.T) {
	s := NewSettingsService(databasetest.TemporarySQLite(t), nil, func() *config.Config { return &config.Config{} })
	if s.Value("unsupported") != 0 {
		t.Fatal("unregistered setting has a value")
	}
	if _, err := s.UpdateWithBrand(map[string]int{"unsupported": 1}, api.BrandPatch{}); err == nil {
		t.Fatal("accepted unknown setting")
	}
	before := s.Brand()
	subtitle := strings.Repeat("é", api.BrandHomeSubtitleMaxLength+1)
	if _, err := s.UpdateWithBrand(nil, api.BrandPatch{HomeSubtitle: &subtitle}); err == nil {
		t.Fatal("accepted long home subtitle")
	}
	if s.Brand() != before {
		t.Fatal("invalid brand patch was committed")
	}
}
