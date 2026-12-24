package resident

import (
	"errors"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

func (s *Service) prepareRecoveryInputs(row *sandboxrecord.Resident) (gateway.Spec, error) {
	if !row.HasProject() {
		return gateway.Spec{}, errors.New("sandbox has no project owner")
	}
	spec, err := s.projectSpec(row, true)
	if err == nil {
		row.GitBindingsFingerprint = gitBindingsFingerprint(spec.GitCredentials)
	}
	return spec, err
}
