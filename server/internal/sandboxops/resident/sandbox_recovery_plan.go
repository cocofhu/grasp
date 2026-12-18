package resident

import (
	"errors"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *Service) prepareRecoveryInputs(row *sandboxrecord.Resident) (sandbox.Spec, error) {
	if row.FolderID == nil || row.FolderOwner == "" {
		return sandbox.Spec{}, errors.New("sandbox has no folder owner")
	}
	spec, err := s.folderSpec(row, true)
	if err == nil {
		row.GitBindingsFingerprint = gitBindingsFingerprint(spec.GitCredentials)
	}
	return spec, err
}
