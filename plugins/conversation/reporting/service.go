package reporting

import "gorm.io/gorm"

// Service reads token analytics, events and pricing for the installation.
type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }
