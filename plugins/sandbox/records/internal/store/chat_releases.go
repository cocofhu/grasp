package store

import (
	"context"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Keep the old binding on the allocation. The conversation itself may have a
// different chat ID, or no longer exist, by the time a controller resumes it.
func (s *Records) DeferChatRelease(ctx context.Context, id uint, chatID string) error {
	return s.editChatReleases(ctx, id, func(row *sandboxschema.Sandbox) error {
		if row.Status == sandboxstate.SandboxStatusRunning || row.WorkspaceLeases.Writer != "" {
			return sandboxapi.ErrWorkspaceBusy
		}
		if !slices.Contains(row.PendingChatReleases, chatID) {
			row.PendingChatReleases = append(row.PendingChatReleases, chatID)
		}
		return nil
	})
}

func (s *Records) ConfirmChatReleases(ctx context.Context, id uint, chatIDs []string) error {
	return s.editChatReleases(ctx, id, func(row *sandboxschema.Sandbox) error {
		row.PendingChatReleases = slices.DeleteFunc(row.PendingChatReleases, func(chatID string) bool {
			return slices.Contains(chatIDs, chatID)
		})
		return nil
	})
}

func (s *Records) editChatReleases(ctx context.Context, id uint, edit func(*sandboxschema.Sandbox) error) error {
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row sandboxschema.Sandbox
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "status", "workspace_leases", "pending_chat_releases").First(&row, id).Error; err != nil {
			return err
		}
		if err := liveWorkspace(tx, &row); err != nil {
			return err
		}
		if err := edit(&row); err != nil {
			return err
		}
		return tx.Model(&row).Select("pending_chat_releases").UpdateColumns(&row).Error
	})
}
