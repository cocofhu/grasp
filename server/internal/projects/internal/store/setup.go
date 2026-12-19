package store

import "context"

// SaveSetupConfig fences simultaneous Git catalog changes on other replicas.
func (s *Store) SaveSetupConfig(ctx context.Context, project *Project) error {
	change := s.dbFor(ctx).Model(&Project{}).
		Where("id = ? AND owner = ? AND revision = ?", project.ID, project.Owner, project.Revision).
		Select("SetupScripts", "Revision").Updates(&Project{SetupScripts: project.SetupScripts, Revision: project.Revision + 1})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected != 1 {
		return changed()
	}
	project.Revision++
	return nil
}
