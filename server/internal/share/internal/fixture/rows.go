package fixture

import (
	sharestore "github.com/cocofhu/grasp/internal/share/internal/store"
	"gorm.io/gorm"
)

type Link sharestore.GateShareLink
type Nonce sharestore.GateShareNonce

func CreateLink(db *gorm.DB, row *Link) error {
	return db.Create((*sharestore.GateShareLink)(row)).Error
}

func FirstLink(db *gorm.DB, row *Link) error {
	return db.First((*sharestore.GateShareLink)(row)).Error
}

func TakeLink(db *gorm.DB, row *Link) error {
	return db.Take((*sharestore.GateShareLink)(row)).Error
}

func TakeNonce(db *gorm.DB, row *Nonce) error {
	return db.Take((*sharestore.GateShareNonce)(row)).Error
}

func Links(db *gorm.DB) *gorm.DB {
	return db.Model(&sharestore.GateShareLink{})
}

func Nonces(db *gorm.DB) *gorm.DB {
	return db.Model(&sharestore.GateShareNonce{})
}
