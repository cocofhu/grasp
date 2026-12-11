package sandbox

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"gorm.io/gorm"
)

type previewRecords struct{ db *gorm.DB }

// NewPreviewRecords uses the server's sandbox records for preview ownership.
func NewPreviewRecords(db *gorm.DB) api.PreviewRecords { return &previewRecords{db: db} }

func (s *previewRecords) RunNode(runID, nodeID string) (api.PreviewBinding, error) {
	row, err := ReadRunNode(s.db, runID, nodeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var resident models.Sandbox
		err = s.soloPreviewSandboxes(runID).Where("solo_sessions.run_id = ?", runID).First(&resident).Error
		row = sandboxrecord.Resident(resident)
	}
	return previewBinding(row), err
}

func previewBinding(row sandboxrecord.Resident) api.PreviewBinding {
	return api.PreviewBinding{
		ID: row.ID, Name: row.Name, Profile: row.Profile, RunID: row.RunID, NodeID: row.NodeID,
		ThreadID: row.ThreadID, Token: row.Token,
		Running: row.Status == models.SandboxStatusRunning, Solo: row.Purpose == models.SandboxPurposeSolo,
	}
}

// ReadRunNode returns the latest run sandbox row of a run's node. When
// the node has none of its own, the run's shared sandbox serves every node and
// is returned instead. Runs without a shared sandbox see the plain run+node
// lookup.
func ReadRunNode(db *gorm.DB, runID, nodeID string) (sandboxrecord.Resident, error) {
	return NewRecords(db).RunNode(runID, nodeID)
}

// soloPreviewSandbox resolves only the current sandbox of a running Solo
// session. Older rows have no NodeID; the MCP node has always been "solo".
// Checking the session's SandboxID also rejects previous restart generations.
func (s *previewRecords) SoloNode(runID, nodeID string) (api.PreviewBinding, lang.Tag, bool) {
	if s.db == nil || runID == "" || nodeID != models.SoloNodeID {
		return api.PreviewBinding{}, lang.Default, false
	}
	var row struct {
		models.Sandbox
		AgentLanguage string
	}
	err := s.soloPreviewSandboxes(runID).Select("sandboxes.*, solo_sessions.agent_language").
		Order("sandboxes.updated_at desc").First(&row).Error
	return previewBinding(sandboxrecord.Resident(row.Sandbox)), lang.OrDefault(lang.Tag(row.AgentLanguage)), err == nil && strings.TrimSpace(row.Name) != ""
}

func (s *previewRecords) soloPreviewSandboxes(runID string) *gorm.DB {
	return s.db.Model(&models.Sandbox{}).
		Joins("JOIN solo_sessions ON solo_sessions.sandbox_id = sandboxes.id AND solo_sessions.id = sandboxes.thread_id AND solo_sessions.agent_name = sandboxes.profile").
		Where("sandboxes.run_id = ? AND sandboxes.purpose = ? AND sandboxes.node_id IN ? AND solo_sessions.status = ?",
			runID, models.SandboxPurposeSolo, []string{"", "solo"}, models.SoloStatusRunning)
}

// OwnedSolo resolves the current Solo session for a direct preview
// and checks its owner before a drawer can use it.
func (s *previewRecords) OwnedSolo(runID, user string) (api.PreviewBinding, bool) {
	if s.db == nil || runID == "" || user == "" {
		return api.PreviewBinding{}, false
	}
	var sb models.Sandbox
	err := s.soloPreviewSandboxes(runID).Where("solo_sessions.user_id = ? AND sandboxes.status = ?", user, models.SandboxStatusRunning).First(&sb).Error
	return previewBinding(sandboxrecord.Resident(sb)), err == nil
}

// PinSoloArtifact persists the pin only for the session's current sandbox.
func (s *previewRecords) PinSoloArtifact(runID, nodeID, name string) error {
	if nodeID != models.SoloNodeID {
		return errors.New("Solo sandbox is not active")
	}
	result := s.db.Model(&models.Sandbox{}).
		Where("status = ? AND id IN (?)", models.SandboxStatusRunning, s.soloPreviewSandboxes(runID).Select("sandboxes.id")).
		UpdateColumn("preview_artifact", name)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("Solo sandbox is not active")
	}
	return nil
}
