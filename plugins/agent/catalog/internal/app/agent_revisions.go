package app

import "strings"

// ListRevisions reads the Agent's sidecar history in descending commit order.
func (s *AgentService) ListRevisions(agent string, limit int) ([]VcsCommitMeta, error) {
	s, viewErr := s.view()
	if viewErr != nil {
		return nil, viewErr
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return nil, err
	}
	defer unlock()
	return s.vcs.ListRevisions(agent, limit)
}

// DiffRevision returns the recorded change in one Agent revision.
func (s *AgentService) DiffRevision(agent, sha string) (string, error) {
	s, viewErr := s.view()
	if viewErr != nil {
		return "", viewErr
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.vcs.DiffRevision(agent, sha)
}

// RestoreWorkspaceVcs restores workspace to a revision.
func (s *AgentService) RestoreWorkspaceVcs(agent, sha, author, reason string) (string, error) {
	if s.versions != nil {
		return editProfile(s, func(w *AgentService) (string, error) { return w.RestoreWorkspaceVcs(agent, sha, author, reason) })
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return "", lockErr
	}
	defer unlock()
	return s.vcs.RestoreRevision(agent, sha, author, strings.TrimSpace(reason))
}

// SaveAgentWithVcs saves agent files and records one studio revision for the save.
func (s *AgentService) SaveAgentWithVcs(a Agent, author, reason string, recordVcs bool) ([]string, error) {
	if s.versions != nil {
		return editProfile(s, func(w *AgentService) ([]string, error) { return w.SaveAgentWithVcs(a, author, reason, recordVcs) })
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	// Validate before EnsureBaseline, which commits a baseline revision: a
	// rejected save must not leave anything behind.
	w, err := s.prepareSave(a)
	if err != nil {
		return nil, err
	}
	var before []AgentFile
	if recordVcs && s.vcs != nil {
		if err := s.vcs.EnsureBaseline(a.Name); err != nil {
			return nil, err
		}
		before, err = s.readFiles(a.Name, nil)
		if err != nil {
			return nil, err
		}
	}
	if !recordVcs || s.vcs == nil {
		return nil, w.publish(nil)
	}
	var revisions []string
	err = w.publish(func() error {
		var commitErr error
		revisions, commitErr = s.vcs.CommitStudioSave(a.Name, before, a.Files, author, reason)
		return commitErr
	})
	return revisions, err
}

// isWorkspacePlaceholder reports internal git tracking files hidden from listings.
func isWorkspacePlaceholder(name string) bool {
	return name == PlaceholderFileName
}
