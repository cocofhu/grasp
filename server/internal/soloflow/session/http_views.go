package session

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

// SessionRecord reads the saved session after checking its owner.
func (s *SoloService) SessionRecord(id, user string) (soloapi.SessionRecord, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return soloapi.SessionRecord{}, err
	}
	return solo.PresentSession(row), nil
}

// PreviewModelContext reads the saved route and available tiers from one session.
func (s *SoloService) PreviewModelContext(id, user string) (soloapi.SessionRecord, []string, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return soloapi.SessionRecord{}, nil, err
	}
	return solo.PresentSession(row), s.ServiceTiers(row), nil
}

// SandboxResources reads the current sandbox namespace of an owned session.
func (s *SoloService) SandboxResources(id, user string) (soloapi.SandboxResources, error) {
	row, err := s.ResourceSandbox(id, user)
	if err != nil {
		return soloapi.SandboxResources{}, err
	}
	return soloapi.SandboxResources{
		RunID: row.RunID, Running: row.Status == models.SandboxStatusRunning, PreviewArtifact: row.PreviewArtifact,
	}, nil
}

// RenameSession changes the title and returns the resulting session view.
func (s *SoloService) RenameSession(id, user, title string) (soloapi.SessionRecord, error) {
	row, err := s.Rename(id, user, title)
	if err != nil {
		return soloapi.SessionRecord{}, err
	}
	return solo.PresentSession(row), nil
}

// Transcript reads the full saved transcript of an owned session.
func (s *SoloService) Transcript(id, user string) ([]soloapi.Message, error) {
	rows, err := s.Messages(id, user)
	if err != nil {
		return nil, err
	}
	return solo.PresentMessages(rows), nil
}
