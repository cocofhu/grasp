package app

import (
	"errors"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
)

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

// SaveStudioAgent checks the editor's snapshot inside the same checkout and
// critical section as the write. SQL publication also fences concurrent nodes.
func (s *AgentService) SaveStudioAgent(a Agent, expectedRevision, author, reason string) (string, error) {
	if s.versions != nil {
		revision, err := editProfile(s, func(w *AgentService) (string, error) {
			return w.SaveStudioAgent(a, expectedRevision, author, reason)
		})
		if errors.Is(err, store.ErrConflict) {
			return "", api.ErrStudioConflict
		}
		return revision, err
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return "", err
	}
	defer unlock()
	current, ok, err := s.getUnlocked(a.Name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", api.ErrStudioConflict
	}
	if err := profileCompatibility.Run(&current, current.AcpBackend); err != nil {
		return "", err
	}
	if api.StudioRevision(current) != expectedRevision {
		return "", api.ErrStudioConflict
	}
	if _, err := s.saveWithVcsUnlocked(a, author, reason, true, current.Files); err != nil {
		return "", err
	}
	// Read back the normalized profile before releasing the lock. A second
	// request after publication could accidentally acknowledge another writer.
	saved, ok, err := s.getUnlocked(a.Name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrWorkspaceAgentMissing
	}
	return api.StudioRevision(saved), nil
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
	return s.saveWithVcsUnlocked(a, author, reason, recordVcs, nil)
}

func (s *AgentService) saveWithVcsUnlocked(a Agent, author, reason string, recordVcs bool, before []AgentFile) ([]string, error) {
	// Validate before EnsureBaseline, which commits a baseline revision: a
	// rejected save must not leave anything behind.
	w, err := s.prepareSave(a)
	if err != nil {
		return nil, err
	}
	if recordVcs && s.vcs != nil {
		if err := s.vcs.EnsureBaseline(a.Name); err != nil {
			return nil, err
		}
		if before == nil {
			before, err = s.readFiles(a.Name, nil)
			if err != nil {
				return nil, err
			}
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
