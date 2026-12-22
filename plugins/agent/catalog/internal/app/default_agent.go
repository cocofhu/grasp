package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

// EnsureDefaultAgent reports whether a customized default Agent needs the user's attention.
func (s *AgentService) EnsureDefaultAgent(loc DefaultAgentInstructions, templates []DefaultAgentInstructions, seed func() Agent) (bool, error) {
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return false, lockErr
	}
	defer unlock()
	dir := filepath.Join(s.root, profile.DefaultAgentName)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return true, nil
		}
		return updateDefaultAgentLanguage(dir, loc, templates)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return false, s.saveUnlocked(seed())
}

// Update the language and built-in instructions without rewriting user settings.
func updateDefaultAgentLanguage(dir string, loc DefaultAgentInstructions, templates []DefaultAgentInstructions) (bool, error) {
	configPath := filepath.Join(dir, "agent.json")
	configData, err := readDefaultAgentFile(configPath)
	if err != nil {
		return false, err
	}
	var cfg map[string]json.RawMessage
	if json.Unmarshal(configData, &cfg) != nil || cfg == nil {
		return true, nil
	}
	var savedLanguage lang.Tag
	if json.Unmarshal(cfg["language"], &savedLanguage) != nil || savedLanguage == "" {
		return true, nil
	}
	workspace := filepath.Join(dir, profile.WorkDirName)
	info, err := os.Lstat(workspace)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return savedLanguage != loc.Language, nil
	}
	if err != nil {
		return false, err
	}
	path := filepath.Join(workspace, "AGENTS.md")
	instructions, err := readDefaultAgentFile(path)
	if err != nil {
		return false, err
	}
	var templateLanguage lang.Tag
	for _, source := range templates {
		if string(instructions) == source.Content {
			templateLanguage = source.Language
			break
		}
	}
	if templateLanguage == "" {
		// For custom or removed instructions, only the saved setting identifies the language.
		return savedLanguage != loc.Language, nil
	}
	if savedLanguage != templateLanguage {
		return true, nil
	}
	if savedLanguage == loc.Language {
		return false, nil
	}
	cfg["language"], err = json.Marshal(loc.Language)
	if err != nil {
		return false, err
	}
	updated, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	if err := replaceDefaultAgentFile(path, []byte(loc.Content)); err != nil {
		return false, err
	}
	if err := replaceDefaultAgentFile(configPath, updated); err != nil {
		return false, errors.Join(err, replaceDefaultAgentFile(path, instructions))
	}
	return false, nil
}

// A removed file or a user-supplied symlink is a customization.
func readDefaultAgentFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// Replace a single file through rename. The rest of the workspace may contain
// user files, executable scripts and directories that an Agent save would rewrite.
func replaceDefaultAgentFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".onboarding-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
