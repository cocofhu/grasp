package services

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

// ensureOnboardingSolo reports whether a customized Solo needs the user's attention.
func (s *AgentService) ensureOnboardingSolo(loc onboardingLocale, configuration modelrouting.Configuration, ids []string, region string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, OnboardingSoloAgentName)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return true, nil
		}
		return updateSoloLanguage(dir, loc)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	solo := Agent{
		Name:         OnboardingSoloAgentName,
		Language:     string(loc.Language),
		AcpBackend:   models.AcpBackend(configuration.Backend),
		ModelBinding: &modelrouting.Binding{Kind: string(models.ModelBindingConfiguration), ConfigurationID: configuration.ID, ConfigurationIDs: append([]string(nil), ids...)},
		Capabilities: &models.AgentCapabilities{Interaction: models.InteractionAuto, Tools: []string{
			models.ToolAskQuestion, models.ToolAskForm, models.ToolSetArtifactPreview, models.ToolSetPreview,
		}, Reads: []string{"*"}},
		Files: []AgentFile{{Path: "AGENTS.md", Content: loc.SoloAgentsMD}},
		MCP:   soloDefaultMCP(),
		Env:   map[string]string{},
		Layout: AgentLayout{
			ConfigRoot:   DefaultConfigRootForBackend(models.AcpBackend(configuration.Backend)),
			WorkspaceDir: DefaultWorkspaceDir,
		},
	}
	applyOnboardingAgentRegion(solo.Env, configuration.Backend, region)
	return false, s.saveUnlocked(solo)
}

// Only the language and the matching built-in instructions belong to onboarding.
// Read the config as raw fields so changing language also works for old Agents
// with retired model bindings or settings this server doesn't recognize.
func updateSoloLanguage(dir string, loc onboardingLocale) (bool, error) {
	configPath := filepath.Join(dir, "agent.json")
	configData, err := readSoloFile(configPath)
	if err != nil {
		return false, err
	}
	var cfg map[string]json.RawMessage
	if json.Unmarshal(configData, &cfg) != nil || cfg == nil {
		return true, nil
	}
	var savedLanguage lang.Tag
	if field, ok := cfg["language"]; ok {
		if err := json.Unmarshal(field, &savedLanguage); err != nil {
			return true, nil
		}
	}
	workspace := filepath.Join(dir, WorkDirName)
	info, err := os.Lstat(workspace)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return savedLanguage != loc.Language, nil
	}
	if err != nil {
		return false, err
	}
	path := filepath.Join(workspace, "AGENTS.md")
	instructions, err := readSoloFile(path)
	if err != nil {
		return false, err
	}
	var templateLanguage lang.Tag
	for _, source := range onboardingLocales {
		if string(instructions) == source.SoloAgentsMD {
			templateLanguage = source.Language
			break
		}
	}
	if templateLanguage == "" {
		// For custom or removed instructions, only the saved setting identifies the language.
		return savedLanguage != loc.Language, nil
	}
	// Before the language field existed the wizard could write either template.
	if savedLanguage != "" && savedLanguage != templateLanguage {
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
	if templateLanguage == loc.Language {
		return false, replaceSoloFile(configPath, updated)
	}
	if err := replaceSoloFile(path, []byte(loc.SoloAgentsMD)); err != nil {
		return false, err
	}
	if err := replaceSoloFile(configPath, updated); err != nil {
		return false, errors.Join(err, replaceSoloFile(path, instructions))
	}
	return false, nil
}

// A removed file or a user-supplied symlink is a customization.
func readSoloFile(path string) ([]byte, error) {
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
func replaceSoloFile(path string, data []byte) error {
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
