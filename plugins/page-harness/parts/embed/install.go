// Package embed installs the preview drawer only in products with a Web shell.
package embed

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/http/mount"
	"github.com/cocofhu/grasp/plugins/page-harness/embed"
)

type Inputs struct {
	DB *gorm.DB
}

func Install(in Inputs) ([]mount.DrawerFactory, error) {
	store := embed.NewStore(in.DB)
	return []mount.DrawerFactory{func(host mount.DrawerHost) mount.Drawer {
		return embed.NewDrawer(host, store)
	}}, nil
}
