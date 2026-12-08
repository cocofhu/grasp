package store

import "context"

func (s *Store) DeleteVersionsAndHead(ctx context.Context, workflowID string) error {
	db := s.db.For(ctx)
	if err := db.Where("workflow_id = ?", workflowID).Delete(&WorkflowVersion{}).Error; err != nil {
		return err
	}
	return db.Delete(&WorkflowDef{}, "id = ?", workflowID).Error
}
