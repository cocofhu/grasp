package app

import "gorm.io/gorm"

// Owners locks the task space only while persisting comparison metadata.
type Owners struct {
	LockSpace func(tx *gorm.DB, id string) error
}
