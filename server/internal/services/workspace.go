package services

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

var (
	// ErrWorkspaceMissing means the singleton workspace row is missing; the
	// database was not initialized by this server version.
	ErrWorkspaceMissing = errors.New("workspace not initialized")
	// ErrEmptyWorkspaceName is returned when the workspace name is blank.
	ErrEmptyWorkspaceName = apperr.New(http.StatusBadRequest, apperr.WorkspaceNameRequired, "enter a workspace name", nil)
)

// WorkspaceService reads and updates the singleton workspace configuration.
type WorkspaceService struct{ db *gorm.DB }

// NewWorkspaceService builds the service.
func NewWorkspaceService(db *gorm.DB) *WorkspaceService { return &WorkspaceService{db: db} }

func loadWorkspace(db *gorm.DB) (models.Workspace, error) {
	var p models.Workspace
	if err := db.First(&p, "id = ?", models.WorkspaceID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.Workspace{}, ErrWorkspaceMissing
		}
		return models.Workspace{}, err
	}
	return p, nil
}

// Workspace returns the workspace configuration.
func (s *WorkspaceService) Workspace() (models.Workspace, error) {
	if s == nil || s.db == nil {
		return models.Workspace{}, ErrWorkspaceMissing
	}
	return loadWorkspace(s.db)
}

// Update patches name/description/unknownModelDisplayName.
// Nil pointers mean "leave unchanged". Non-nil unknownModelDisplayName is
// normalized (trim; empty/default label → unset; >64 runes → error).
func (s *WorkspaceService) Update(name *string, description *string, unknownModelDisplayName *string) (models.Workspace, error) {
	p, err := loadWorkspace(s.db)
	if err != nil {
		return models.Workspace{}, err
	}
	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" {
			return models.Workspace{}, ErrEmptyWorkspaceName
		}
		p.Name = n
	}
	if description != nil {
		p.Description = *description
	}
	if unknownModelDisplayName != nil {
		normalized, err := NormalizeUnknownModelDisplayName(*unknownModelDisplayName)
		if err != nil {
			return models.Workspace{}, err
		}
		p.UnknownModelDisplayName = normalized
	}
	p.UpdatedAt = time.Now()
	if err := s.db.Save(&p).Error; err != nil {
		return models.Workspace{}, err
	}
	return p, nil
}

// VariablesForWorkflow returns the workflow's own default variables (plaintext).
func (s *WorkspaceService) VariablesForWorkflow(workflowID string) []models.WorkspaceVariable {
	var wf models.WorkflowDef
	if err := s.db.Select("id", "defaults").First(&wf, "id = ?", workflowID).Error; err != nil || wf.Defaults == nil {
		return nil
	}
	return wf.Defaults.Variables
}

// WorkspaceTokenBreakdown summarizes all ledger usage with the workflow
// subtotal. A nil field means no usage was reported for that scope (UI "—");
// a non-nil 0 means reported and totals to zero.
type WorkspaceTokenBreakdown struct {
	Total    *int64 // All sources (nil when no source reported).
	Workflow *int64
}

// TokenBreakdown sums every ledger source, matching GlobalTokenStats.
func (s *WorkspaceService) TokenBreakdown() WorkspaceTokenBreakdown {
	type row struct {
		Source models.TokenLedgerSource
		Total  int64
	}
	var rows []row
	s.db.Model(&models.TokenUsageEvent{}).
		Select("source, SUM(" + ledgerTotalSQL + ") AS total").
		Group("source").Scan(&rows)
	var out WorkspaceTokenBreakdown
	for _, r := range rows {
		if ledgerSource(r.Source) == models.TokenLedgerSourceWorkflow {
			if out.Workflow == nil {
				out.Workflow = new(int64)
			}
			*out.Workflow += r.Total
		}
		if out.Total == nil {
			out.Total = new(int64)
		}
		*out.Total += r.Total
	}
	return out
}

// WorkflowCount returns how many workflows exist.
func (s *WorkspaceService) WorkflowCount() int64 {
	var n int64
	s.db.Model(&models.WorkflowDef{}).Count(&n)
	return n
}
