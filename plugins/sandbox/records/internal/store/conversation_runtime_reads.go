package store

import (
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func (s *Records) HasResident(id uint) (bool, error) {
	var count int64
	err := s.connection().Model(&sandboxschema.Sandbox{}).Where("id = ?", id).Count(&count).Error
	return count != 0, err
}
