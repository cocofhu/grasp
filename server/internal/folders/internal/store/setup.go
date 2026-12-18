package store

import "context"

// SaveSetupConfig fences simultaneous Git catalog changes on other replicas.
func (s *Store) SaveSetupConfig(ctx context.Context, f *Folder) error {
	change := s.dbFor(ctx).Model(&Folder{}).
		Where("id = ? AND owner = ? AND revision = ?", f.ID, f.Owner, f.Revision).
		Select("SetupScripts", "Revision").Updates(&Folder{SetupScripts: f.SetupScripts, Revision: f.Revision + 1})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected != 1 {
		return changed()
	}
	f.Revision++
	return nil
}
