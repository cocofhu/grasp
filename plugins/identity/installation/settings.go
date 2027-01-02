package installation

import (
	"fmt"
	"net/http"
	"strings"

	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	"github.com/cocofhu/grasp/plugins/identity/installation/internal/store"
	config "github.com/cocofhu/grasp/plugins/identity/settings"
)

// SettingsService combines immutable startup settings with editable branding.
type SettingsService struct {
	store store.Store
	cfg   config.Config
}

func NewSettingsService(db *gorm.DB, cfg config.Config) *SettingsService {
	return &SettingsService{store: store.New(db), cfg: cfg}
}

var _ api.Settings = (*SettingsService)(nil)

func (s *SettingsService) Read() (api.SettingsResponse, error) {
	brand, err := s.store.Brand()
	if err != nil {
		return api.SettingsResponse{}, err
	}
	return api.SettingsResponse{Brand: brand, Items: []api.SettingItem{
		{Key: api.KeyMaxSandboxes, Value: s.cfg.MaxSandboxes},
		{Key: api.KeySandboxMemoryMB, Value: s.cfg.MemoryMB},
		{Key: api.KeySandboxIdleTTLMin, Value: s.cfg.IdleTTLMinutes},
		{Key: api.KeyAgentIdleMin, Value: (s.cfg.ChatIdleTimeoutSeconds + 59) / 60},
	}}, nil
}

func (s *SettingsService) UpdateBrand(brand api.BrandPatch) error {
	if err := validateBrandPatch(brand); err != nil {
		return err
	}
	return s.store.SettingsTransaction(func(tx store.Store) error {
		if brand.ProductName != nil {
			if err := tx.SaveSetting(api.KeyBrandProductName, strings.TrimSpace(*brand.ProductName)); err != nil {
				return err
			}
		}
		if brand.HomeSubtitle != nil {
			return tx.SaveSetting(api.KeyBrandHomeSubtitle, strings.TrimSpace(*brand.HomeSubtitle))
		}
		return nil
	})
}

func validateBrandPatch(patch api.BrandPatch) error {
	if patch.ProductName != nil && len([]rune(strings.TrimSpace(*patch.ProductName))) > api.BrandProductNameMaxLength {
		return apperr.New(http.StatusBadRequest, identitycodes.BrandProductNameTooLong, fmt.Sprintf("the product name can have at most %d characters", api.BrandProductNameMaxLength), map[string]any{"max": api.BrandProductNameMaxLength})
	}
	if patch.HomeSubtitle != nil && len([]rune(strings.TrimSpace(*patch.HomeSubtitle))) > api.BrandHomeSubtitleMaxLength {
		return apperr.New(http.StatusBadRequest, identitycodes.BrandHomeSubtitleTooLong, fmt.Sprintf("the home subtitle can have at most %d characters", api.BrandHomeSubtitleMaxLength), map[string]any{"max": api.BrandHomeSubtitleMaxLength})
	}
	return nil
}
