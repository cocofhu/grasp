// Package knowledge publishes one installation-scoped query service.
package knowledge

import (
	"context"
	"fmt"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/knowledge/schema"
)

type Inputs struct{ DB *gorm.DB }
type Outputs struct {
	Search func(context.Context, string) (string, error) `cap:"knowledge.search"`
}

// The serial number demonstrates instance sharing without storing a global.
func Register(env registry.Env, in Inputs) (Outputs, error) {
	cfg := struct {
		Prefix string `yaml:"prefix"`
	}{Prefix: "query"}
	if err := env.DecodeConfig(&cfg); err != nil {
		return Outputs{}, err
	}
	var serial atomic.Uint64
	return Outputs{Search: func(ctx context.Context, title string) (string, error) {
		var count int64
		err := in.DB.WithContext(ctx).Model(&schema.KnowledgeDocument{}).Where("title = ?", title).Count(&count).Error
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s %d, matches %d", cfg.Prefix, serial.Add(1), count), nil
	}}, nil
}
