package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

// ReadArchive returns the saved container output.
func (s *Records) ReadArchive(name string) (string, error) {
	var rec models.SandboxLog
	if err := s.connection().Where("name = ?", name).First(&rec).Error; err != nil {
		return "", gorm.ErrRecordNotFound
	}
	return rec.Content, nil
}

// ReadNodeArchive gives precedence to the latest capture for the run node.
// A shared sandbox's archive can be attributed to a different node.
func (s *Records) ReadNodeArchive(runID, nodeID string, row sandboxrecord.Resident) (string, error) {
	var rec models.SandboxLog
	query := s.connection().Where("run_id = ?", runID)
	if nodeID != "" {
		query = query.Where("node_id = ?", nodeID)
	}
	if err := query.Order("updated_at desc").First(&rec).Error; err != nil {
		if row.Shared && row.Name != "" && s.connection().Where("name = ?", row.Name).First(&rec).Error == nil {
			return rec.Content, nil
		}
		return "", gorm.ErrRecordNotFound
	}
	return rec.Content, nil
}

// SaveArchive upserts one capture, using the live record's attribution when
// it is still available.
func (s *Records) SaveArchive(name, content string) error {
	rec := models.SandboxLog{Name: name, Content: content}
	if row, err := s.ByName(name); err == nil {
		rec.RunID = row.RunID
		rec.NodeID = row.NodeID
		rec.Profile = row.Profile
	}
	return s.connection().Where(models.SandboxLog{Name: name}).
		Assign(map[string]any{
			"run_id":     rec.RunID,
			"node_id":    rec.NodeID,
			"profile":    rec.Profile,
			"content":    rec.Content,
			"updated_at": time.Now(),
		}).FirstOrCreate(&models.SandboxLog{}).Error
}

func (s *Records) RunArchives(runID string) []sandboxapi.ArchivedLog {
	var rows []models.SandboxLog
	if err := s.connection().Where("run_id = ?", runID).
		Order("node_id asc, updated_at asc").Find(&rows).Error; err != nil {
		return nil
	}
	logs := make([]sandboxapi.ArchivedLog, len(rows))
	for i, row := range rows {
		logs[i] = sandboxapi.ArchivedLog{
			ID: row.ID, Name: row.Name, RunID: row.RunID, NodeID: row.NodeID,
			Profile: row.Profile, Content: row.Content, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
	}
	return logs
}
