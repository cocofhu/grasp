package artifacts

import (
	"context"

	"gorm.io/gorm"
)

type Remover interface {
	Remove(context.Context) error
}

type DBRemover interface {
	RemoveDB(*gorm.DB) error
}

func DeleteDB(*gorm.DB) error { return nil }

func DeleteContext(context.Context) error { return nil }
