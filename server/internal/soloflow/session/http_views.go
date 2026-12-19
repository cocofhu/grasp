package session

import (
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	solo "github.com/cocofhu/grasp/internal/solo/api/storage"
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

// SandboxResources keeps the artifact pin scoped to the owned conversation.
func (s *SoloService) SandboxResources(id, user string) (soloapi.SandboxResources, error) {
	row, err := s.Require(id, user)
	if err != nil {
		return soloapi.SandboxResources{}, err
	}
	running, err := s.sessionSandboxRunning(row)
	if err != nil {
		return soloapi.SandboxResources{}, err
	}
	return soloapi.SandboxResources{
		SessionID: row.ID, Running: running, PreviewArtifact: row.PreviewArtifact,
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

// MessagePage returns a bounded window of saved messages, oldest first.
func (s *SoloService) MessagePage(id, user, before string, limit int) (soloapi.MessagePage, error) {
	rows, more, err := s.ReadMessagePage(id, user, before, limit)
	if err != nil {
		return soloapi.MessagePage{}, err
	}
	return soloapi.MessagePage{Messages: solo.PresentMessages(rows), HasMore: more}, nil
}
