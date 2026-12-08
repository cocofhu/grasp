package services

import sandboxrecords "github.com/cocofhu/grasp/internal/sandbox"

func (s *SandboxService) SandboxLogName(id uint) (string, error) {
	row, err := s.Get(id)
	if err != nil {
		return "", err
	}
	return row.Name, nil
}

func (s *SandboxService) ReadSandboxArchivedLog(name string) (string, error) {
	return sandboxrecords.NewRecords(s.db).ReadArchive(name)
}
