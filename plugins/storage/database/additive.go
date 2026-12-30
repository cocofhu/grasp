package database

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// UpgradeAdditive is an offline, explicit transition between pinned products.
// Existing tables, the tenant and the previous fingerprint must all match.
// Retain the old metadata until even non-transactional DDL has been verified.
func (s *Schema) UpgradeAdditive(cfg config.DatabaseConfig, sources map[string][]string) error {
	db, err := connect(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = Close(db) }()
	return withSchemaLock(db, func(tx *gorm.DB) error {
		return s.upgradePinned(tx, cfg, sources, nil)
	})
}

func (s *Schema) upgradePinned(tx *gorm.DB, cfg config.DatabaseConfig, sources map[string][]string, online *OnlineUpgradePlan) error {
	expected, err := s.expectedSchema(tx)
	if err != nil {
		return err
	}
	actual, err := readSchemaSnapshot(tx)
	if err != nil {
		return err
	}
	var rows []bootstrap
	if err := tx.Limit(2).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].ID != 1 || !rows[0].Complete {
		return errors.New("incomplete installation")
	}
	state := rows[0]
	if _, err := s.installationID(tx, cfg.TenantID); err != nil {
		return err
	}
	if online != nil && fingerprint(expected) != online.TargetFingerprint {
		return errors.New("unexpected online upgrade target schema")
	}
	if state.ProductID == s.productID && state.Fingerprint == fingerprint(expected) && actual.String() == expected {
		return nil
	}
	extras, err := s.upgradeAdditions(state, expected, actual, sources, online)
	if err != nil {
		return err
	}
	if err := verifyAdditiveSource(tx, state, expected, actual, extras); err != nil {
		return err
	}
	if err := s.createMissingTables(tx, actual); err != nil {
		return err
	}
	installed, err := readSchemaSnapshot(tx)
	if err != nil {
		return err
	}
	if installed.String() != expected {
		return errors.New("upgrade verification failed")
	}
	r := tx.Model(&bootstrap{}).Where("id = ? AND product_id = ? AND fingerprint = ?", state.ID, state.ProductID, state.Fingerprint).Updates(map[string]any{"product_id": s.productID, "fingerprint": fingerprint(expected)})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errors.New("installation changed during upgrade")
	}
	return nil
}

func (s *Schema) upgradeAdditions(state bootstrap, expected string, actual snapshot, sources map[string][]string, online *OnlineUpgradePlan) ([]string, error) {
	if online != nil {
		return online.additions(state, actual)
	}
	extras, ok := sources[state.ProductID]
	if !ok || len(s.productID) != 64 {
		return nil, errors.New("unsupported upgrade source")
	}
	// The same product may have shipped before and after an additive
	// migration. Only the explicitly compatible, already complete schema
	// can advance its product ID without treating live tables as additions.
	if len(s.previousProductID) == 64 && state.ProductID == s.previousProductID && state.Fingerprint == fingerprint(expected) {
		return nil, nil
	}
	return extras, nil
}

func verifyAdditiveSource(tx *gorm.DB, state bootstrap, expected string, actual snapshot, extras []string) error {
	old := snapshot{}
	missing := map[string]bool{}
	for _, name := range extras {
		missing[name] = true
	}
	for block := range strings.SplitSeq(strings.TrimSuffix(expected, "\n"), "\n\n") {
		var name string
		if _, err := fmt.Sscanf(block, "table %q", &name); err != nil {
			return err
		}
		want := block + "\n"
		got, exists := actual[name]
		if exists && got != want {
			return fmt.Errorf("unexpected structure for %q", name)
		}
		if missing[name] {
			delete(missing, name)
			if exists {
				if err := emptyAddition(tx, name); err != nil {
					return err
				}
			}
		} else {
			if !exists {
				return fmt.Errorf("missing installation table %q", name)
			}
			old[name] = want
		}
	}
	if len(missing) > 0 || fingerprint(old.String()) != state.Fingerprint {
		return errors.New("upgrade source schema mismatch")
	}
	for name := range actual {
		if !strings.Contains("\n"+expected, "\ntable \""+name+"\"\n") {
			return fmt.Errorf("unexpected installation table %q", name)
		}
	}
	return nil
}

func emptyAddition(tx *gorm.DB, name string) error {
	var count int64
	if err := tx.Table(name).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("nonempty upgrade table %q", name)
	}
	return nil
}
