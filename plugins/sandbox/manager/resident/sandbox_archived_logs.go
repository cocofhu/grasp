package resident

import (
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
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
