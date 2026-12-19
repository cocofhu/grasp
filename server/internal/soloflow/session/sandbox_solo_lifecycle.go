package session

import (
	"github.com/cocofhu/grasp/internal/solobackup"
)

// SetBackupStore wires where stopped workspaces are archived.
func (s *SoloService) SetBackupStore(store solobackup.Store) {
	if s.sbx != nil {
		s.sbx.SetBackupStore(store)
	}
}
