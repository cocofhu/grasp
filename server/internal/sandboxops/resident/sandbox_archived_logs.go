package resident

import (
	sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

func (s *Service) SandboxLogName(id uint) (string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", err
	}
	return row.Name, nil
}

func (s *Service) ReadSandboxArchivedLog(name string) (string, error) {
	return sandboxrecords.NewRecords(s.db).ReadArchive(name)
}

// RunSandboxLogs returns captures ordered by node then capture time.
func (s *Service) RunSandboxLogs(runID string) []sandboxapi.ArchivedLog {
	return sandboxrecords.NewRecords(s.db).RunArchives(runID)
}
