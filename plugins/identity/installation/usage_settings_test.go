package installation

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
	ledgerapi "github.com/cocofhu/grasp/plugins/usage/api"
)

type usageTotals struct {
	ledgerapi.Reader
	rows []ledgerapi.SourceTotal
}

func (u usageTotals) SourceTotals(context.Context) ([]ledgerapi.SourceTotal, error) {
	return u.rows, nil
}

func TestInstallationTotalsDistinguishAbsentAndReportedUsage(t *testing.T) {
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

func TestInstallationRejectsLongSubtitle(t *testing.T) {
	s := NewSettingsService(databasetest.TemporarySQLite(t), config.Config{})
	subtitle := strings.Repeat("é", api.BrandHomeSubtitleMaxLength+1)
	if err := s.UpdateBrand(api.BrandPatch{HomeSubtitle: &subtitle}); err == nil {
		t.Fatal("accepted long home subtitle")
	}
	if got, err := s.Read(); err != nil || got.Brand.HomeSubtitle != "" {
		t.Fatalf("invalid brand patch was committed: %+v %v", got, err)
	}
}
