package storage

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type Services struct{ db database.Handle }

func NewServices(db *gorm.DB) Services { return Services{database.NewHandle(db)} }

var ErrServiceChanged = errors.New("service changed or unavailable")

type ServiceRecord struct {
	sandboxapi.ProjectService
	Epoch, Allocation string
}

func (s Services) List(ctx context.Context, id string) ([]ServiceRecord, error) {
	var rows []schema.SandboxProjectService
	if err := s.db.For(ctx).WithContext(ctx).Where("project_id = ?", id).Order("name, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ServiceRecord, 0, len(rows))
	for _, row := range rows {
		d := ServiceRecord{Epoch: row.Epoch, Allocation: row.Allocation}
		if err := json.Unmarshal(row.Definition, &d.ProjectService); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s Services) Save(ctx context.Context, user, id string, d *ServiceRecord, remove bool) error {
	db := s.db.For(ctx).WithContext(ctx)
	prev := d.Revision
	d.Revision++
	data, err := json.Marshal(d.ProjectService)
	if err != nil {
		return err
	}
	item := schema.SandboxProjectService{ID: d.ID, Actor: user, ProjectID: id, SpaceID: d.SpaceID, Revision: d.Revision, Name: d.Name, Definition: data, Epoch: d.Epoch, Allocation: d.Allocation}
	if prev == 0 && !remove {
		return db.Create(&item).Error
	}
	op := db.Model(&schema.SandboxProjectService{}).Where("project_id = ? AND id = ? AND revision = ?", id, d.ID, prev)
	if remove {
		op = op.Delete(&schema.SandboxProjectService{})
	} else {
		op = op.Select("*").Updates(&item)
	}
	if op.Error != nil {
		return op.Error
	}
	if op.RowsAffected != 1 {
		return ErrServiceChanged
	}
	return nil
}

// RemoveProjectData is called only after the resident and its saved points
// have been released. Other projects and installation usage are retained.
func (s Services) RemoveProjectData(ctx context.Context, id string) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("project_id = ?", id).Delete(&schema.SandboxMetricBucket{}).Error; err != nil {
			return err
		}
		return tx.Where("project_id = ?", id).Delete(&schema.SandboxProjectService{}).Error
	})
}
