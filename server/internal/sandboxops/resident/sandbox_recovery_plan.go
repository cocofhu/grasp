package resident

import (
	"errors"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *Service) prepareRecoveryInputs(row *sandboxrecord.Resident) (sandbox.Spec, error) {
	if !row.HasProject() {
		return sandbox.Spec{}, errors.New("sandbox has no project owner")
	}
	spec, err := s.projectSpec(row, true)
	if err == nil {
		row.GitBindingsFingerprint = gitBindingsFingerprint(spec.GitCredentials)
	}
	return spec, err
}
