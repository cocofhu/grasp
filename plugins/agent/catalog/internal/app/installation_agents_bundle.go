package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

const (
	InstallationAgentsBundleKind          = "installation-agents"
	InstallationAgentsBundleSchemaVersion = 1

	installationAgentsManifestName = "installation.json"
)

var (
	ErrInstallationBundleMissingManifest = apperr.New(http.StatusBadRequest, agentcodes.BundleManifestMissing, "the ZIP has no installation.json, so it is not an installation Agent package", nil)
	ErrInstallationBundleSingleAgent     = apperr.New(http.StatusBadRequest, agentcodes.BundleSingleAgent, "this is a single-Agent ZIP, expected an installation Agent package", nil)
	ErrInstallationBundleInvalidKind     = apperr.New(http.StatusBadRequest, agentcodes.BundleKindInvalid, "the installation.json kind must be installation-agents", nil)
	ErrInstallationBundleRootAgentJSON   = apperr.New(http.StatusBadRequest, agentcodes.BundleRootAgentJSON, "an installation Agent package must not have agent.json at its root", nil)
	ErrInstallationBundleNestedZip       = apperr.New(http.StatusBadRequest, agentcodes.BundleNestedZIP, "an installation Agent package must not contain nested ZIPs", nil)
)

func errBundleManifestInvalid(cause error) error {
	return apperr.Wrap(cause, http.StatusBadRequest, agentcodes.BundleManifestInvalid, "installation.json is invalid: "+cause.Error(), map[string]any{"detail": cause.Error()})
}

func errImportRolledBack(cause error) error {
	return apperr.Wrap(cause, http.StatusBadRequest, agentcodes.ImportRolledBack, "the import failed and was rolled back: "+cause.Error(), map[string]any{"detail": apperr.Param(cause)})
}

// installationAgentsManifest is the root installation.json inside an installation package.
type installationAgentsManifest struct {
	Kind          string   `json:"kind"`
	SchemaVersion int      `json:"schemaVersion"`
	ExportedAt    string   `json:"exportedAt"`
	AgentNames    []string `json:"agentNames"`
}

// agentNames enumerates directories once in ReadDir's lexical order.
// Pending saves and unrelated installation data are not profile names.
func (s *AgentService) agentNames() ([]string, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if e.IsDir() && sanitize(e.Name()) == e.Name() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// ExportInstallationAgentsZIP builds an installation package with every Agent.
func (s *AgentService) ExportInstallationAgentsZIP() ([]byte, error) {
	s, viewErr := s.view()
	if viewErr != nil {
		return nil, viewErr
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()

	names, err := s.agentNames()
	if err != nil {
		return nil, err
	}
	manifest := installationAgentsManifest{
		Kind:          InstallationAgentsBundleKind,
		SchemaVersion: InstallationAgentsBundleSchemaVersion,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		AgentNames:    names,
	}
	meta, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}

	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: installationAgentsManifestName, Method: zip.Store})
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err := w.Write(meta); err != nil {
		_ = zw.Close()
		return nil, err
	}
	for _, name := range names {
		if err := s.writeAgentToZip(zw, name, "agents/"+name+"/"); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if len(out) > profile.InstallationAgentsBundleMaxBytes {
		return nil, profile.ErrInstallationBundleTooLarge
	}
	return out, nil
}

// ImportInstallationAgentsZIP imports an installation package. The whole import rolls
// back on any failure.
func (s *AgentService) ImportInstallationAgentsZIP(raw []byte, mode ImportInstallationAgentsMode) (ImportInstallationAgentsResult, error) {
	if s.versions != nil {
		return editProfile(s, func(w *AgentService) (ImportInstallationAgentsResult, error) {
			return w.ImportInstallationAgentsZIP(raw, mode)
		})
	}
	if int64(len(raw)) > profile.InstallationAgentsBundleMaxBytes {
		return ImportInstallationAgentsResult{}, profile.ErrInstallationBundleTooLarge
	}
	switch mode {
	case ImportInstallationAgentsRename, ImportInstallationAgentsOverwrite:
	default:
		return ImportInstallationAgentsResult{}, fmt.Errorf("%w %q", profile.ErrInstallationImportMode, mode)
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return ImportInstallationAgentsResult{}, errZIPInvalid(err)
	}
	if err := validateBundleLayout(zr); err != nil {
		return ImportInstallationAgentsResult{}, err
	}
	manifest, err := readInstallationAgentsManifest(zr)
	if err != nil {
		return ImportInstallationAgentsResult{}, err
	}
	exports, err := parseBundleAgents(raw, manifest.AgentNames)
	if err != nil {
		return ImportInstallationAgentsResult{}, err
	}

	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return ImportInstallationAgentsResult{}, lockErr
	}
	defer unlock()

	nameMap, planned, err := s.planAgentImport(manifest.AgentNames, mode)
	if err != nil {
		return ImportInstallationAgentsResult{}, err
	}
	snapDir, err := os.MkdirTemp("", "installation-agents-import-*")
	if err != nil {
		return ImportInstallationAgentsResult{}, err
	}
	defer func() { _ = os.RemoveAll(snapDir) }()
	for _, name := range planned.Overwritten {
		if err := copyDir(filepath.Join(s.root, sanitize(name)), filepath.Join(snapDir, sanitize(name))); err != nil {
			return ImportInstallationAgentsResult{}, fmt.Errorf("snapshot Agent %q: %w", name, err)
		}
	}

	var importErr error
	defer func() {
		if importErr == nil {
			return
		}
		for _, name := range planned.Created {
			_ = s.deleteUnlocked(name)
		}
		for _, name := range planned.Overwritten {
			dst := filepath.Join(s.root, sanitize(name))
			_ = os.RemoveAll(dst)
			_ = copyDir(filepath.Join(snapDir, sanitize(name)), dst)
		}
	}()

	for _, origName := range manifest.AgentNames {
		finalName, ok := nameMap[strings.TrimSpace(origName)]
		if !ok {
			continue
		}
		parsed, ok := exports[strings.TrimSpace(origName)]
		if !ok {
			importErr = apperr.New(http.StatusBadRequest, agentcodes.BundleAgentMissing, fmt.Sprintf("the package has no snapshot of Agent %q", origName), map[string]any{"agent": origName})
			return ImportInstallationAgentsResult{}, errImportRolledBack(importErr)
		}
		zipMode := ImportZIPCreate
		if mode == ImportInstallationAgentsOverwrite && slices.Contains(planned.Overwritten, finalName) {
			zipMode = ImportZIPOverwrite
		}
		if _, err := s.applyAgentExport(parsed.export, parsed.files, finalName, zipMode); err != nil {
			importErr = err
			return ImportInstallationAgentsResult{}, errImportRolledBack(err)
		}
	}

	return planned, nil
}

func validateBundleLayout(zr *zip.Reader) error {
	hasManifest, hasRootAgent := false, false
	for _, f := range zr.File {
		name := strings.TrimPrefix(filepath.ToSlash(f.Name), "./")
		if strings.HasSuffix(name, "/") {
			continue
		}
		switch name {
		case installationAgentsManifestName:
			hasManifest = true
		case "agent.json":
			hasRootAgent = true
		}
		if strings.HasSuffix(strings.ToLower(name), ".zip") && strings.HasPrefix(name, "agents/") {
			return ErrInstallationBundleNestedZip
		}
	}
	if !hasManifest {
		if hasRootAgent {
			return ErrInstallationBundleSingleAgent
		}
		return ErrInstallationBundleMissingManifest
	}
	if hasRootAgent {
		return ErrInstallationBundleRootAgentJSON
	}
	return nil
}

func (s *AgentService) planAgentImport(names []string, mode ImportInstallationAgentsMode) (map[string]string, ImportInstallationAgentsResult, error) {
	existingNames := map[string]struct{}{}
	current, err := s.agentNames()
	if err != nil {
		return nil, ImportInstallationAgentsResult{}, err
	}
	for _, name := range current {
		existingNames[name] = struct{}{}
	}

	nameMap := map[string]string{}
	created := []string{}
	overwritten := []string{}
	renamed := map[string]string{}
	for _, origName := range names {
		origName = strings.TrimSpace(origName)
		if origName == "" {
			continue
		}
		finalName := origName
		if _, exists := existingNames[origName]; exists {
			if mode == ImportInstallationAgentsRename {
				normalized, nerr := profile.NormalizeAndValidateAgentName(profile.SuggestAgentRename(origName, existingNames))
				if nerr != nil {
					return nil, ImportInstallationAgentsResult{}, apperr.Wrap(nerr, http.StatusBadRequest, agentcodes.BundleAgentRenameFailed, fmt.Sprintf("cannot find a valid new name for %q: %v", origName, nerr), map[string]any{"agent": origName, "detail": apperr.Param(nerr)})
				}
				finalName = normalized
				renamed[origName] = finalName
				created = append(created, finalName)
				existingNames[finalName] = struct{}{}
			} else {
				overwritten = append(overwritten, origName)
			}
		} else {
			normalized, nerr := profile.NormalizeAndValidateAgentName(origName)
			if nerr != nil {
				return nil, ImportInstallationAgentsResult{}, apperr.Wrap(nerr, http.StatusBadRequest, agentcodes.BundleAgentNameInvalid, fmt.Sprintf("the Agent name %q in the package is invalid: %v", origName, nerr), map[string]any{"agent": origName, "detail": apperr.Param(nerr)})
			}
			finalName = normalized
			created = append(created, finalName)
			existingNames[finalName] = struct{}{}
		}
		nameMap[origName] = finalName
	}

	return nameMap, ImportInstallationAgentsResult{Created: created, Overwritten: overwritten, Renamed: renamed}, nil
}

type parsedBundleAgent struct {
	export agentExportJSON
	files  []AgentFile
}

func readInstallationAgentsManifest(zr *zip.Reader) (installationAgentsManifest, error) {
	var manifest installationAgentsManifest
	for _, f := range zr.File {
		if strings.TrimPrefix(filepath.ToSlash(f.Name), "./") != installationAgentsManifestName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return manifest, errZIPRead(f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return manifest, errZIPRead(f.Name, err)
		}
		if err := json.Unmarshal(b, &manifest); err != nil {
			return manifest, errBundleManifestInvalid(err)
		}
		if strings.TrimSpace(manifest.Kind) != InstallationAgentsBundleKind {
			return manifest, ErrInstallationBundleInvalidKind
		}
		if manifest.SchemaVersion != InstallationAgentsBundleSchemaVersion {
			return manifest, apperr.New(http.StatusBadRequest, agentcodes.BundleSchemaUnsupported, fmt.Sprintf("installation.json schemaVersion %d is not supported", manifest.SchemaVersion), map[string]any{"version": manifest.SchemaVersion})
		}
		return manifest, nil
	}
	return manifest, ErrInstallationBundleMissingManifest
}

func parseBundleAgents(raw []byte, names []string) (map[string]parsedBundleAgent, error) {
	out := map[string]parsedBundleAgent{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		export, files, err := parseZipAgent(bytes.NewReader(raw), int64(len(raw)), "agents/"+name+"/", WorkspaceFileMaxBytes, nil)
		if err != nil {
			return nil, fmt.Errorf("Agent %q：%w", name, err)
		}
		out[name] = parsedBundleAgent{export: export, files: files}
	}
	return out, nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
