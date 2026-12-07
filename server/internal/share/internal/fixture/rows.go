package fixture

import (
	"github.com/cocofhu/grasp/internal/share/compatrows"
	"gorm.io/gorm"
)

type Link compatrows.GateShareLink
type Nonce compatrows.GateShareNonce

func CreateLink(db *gorm.DB, row *Link) error {
	return db.Create((*compatrows.GateShareLink)(row)).Error
}

func FirstLink(db *gorm.DB, row *Link) error {
	return db.First((*compatrows.GateShareLink)(row)).Error
}

func TakeLink(db *gorm.DB, row *Link) error {
	return db.Take((*compatrows.GateShareLink)(row)).Error
}

func TakeNonce(db *gorm.DB, row *Nonce) error {
	return db.Take((*compatrows.GateShareNonce)(row)).Error
}

func Links(db *gorm.DB) *gorm.DB {
	return db.Model(&compatrows.GateShareLink{})
}

func Nonces(db *gorm.DB) *gorm.DB {
	return db.Model(&compatrows.GateShareNonce{})
}
