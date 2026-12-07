// Package sharetest provides fixture operations for tests using share data.
package sharetest

import (
	"github.com/cocofhu/grasp/internal/share/internal/fixture"
	"gorm.io/gorm"
)

type Link = fixture.Link
type Nonce = fixture.Nonce

func CreateLink(db *gorm.DB, row *Link) error { return fixture.CreateLink(db, row) }
func FirstLink(db *gorm.DB, row *Link) error  { return fixture.FirstLink(db, row) }
func TakeLink(db *gorm.DB, row *Link) error   { return fixture.TakeLink(db, row) }
func TakeNonce(db *gorm.DB, row *Nonce) error { return fixture.TakeNonce(db, row) }
func Links(db *gorm.DB) *gorm.DB              { return fixture.Links(db) }
func Nonces(db *gorm.DB) *gorm.DB             { return fixture.Nonces(db) }
