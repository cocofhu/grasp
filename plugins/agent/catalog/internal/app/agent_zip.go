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
	"strings"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/api/agenterr"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

const AgentExportSchemaVersion = 1

// agentExportJSON is the root agent.json inside an export ZIP.
type agentExportJSON struct {
	ModelBinding       *modelrouting.AgentBinding `json:"modelBinding,omitempty"`
	CredentialBindings map[string]*string         `json:"credentialBindings,omitempty"`
	Name               string                     `json:"name"`
	AcpBackend         clicatalog.Backend         `json:"acpBackend,omitempty"`
	MCP                []MCPServer                `json:"mcp,omitempty"`
	Env                map[string]string          `json:"env,omitempty"`
	Layout             *AgentLayout               `json:"layout,omitempty"`
	Capabilities       *grants.AgentCapabilities  `json:"capabilities,omitempty"`
	Icon               *AgentIcon                 `json:"icon,omitempty"`
	SchemaVersion      int                        `json:"schemaVersion"`
	ExportedAt         string                     `json:"exportedAt"`
}

func (e *agentExportJSON) UnmarshalJSON(data []byte) error {
	if err := profile.RejectEmojiIdentity(data); err != nil {
		return err
	}
	if err := profile.RejectUnknownIconFields(data); err != nil {
		return err
	}
	type plain agentExportJSON
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := profile.ValidateAgentIcon(next.Icon); err != nil {
		return err
	}
	*e = agentExportJSON(next)
	return nil
}

// ExportZIP builds a portable ZIP for one agent from on-disk state.
func (s *AgentService) ExportZIP(name string) ([]byte, error) {
	s, viewErr := s.view()
	if viewErr != nil {
		return nil, viewErr
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return nil, lockErr
	}
	defer unlock()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	if err := s.writeAgentToZip(zw, name, ""); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeAgentToZip writes one agent's export snapshot into zw under prefix
// ("" for single-agent ZIP, "agents/{name}/" for installation packages).
// agent.json is stored uncompressed. Caller must hold the catalog lock.
func (s *AgentService) writeAgentToZip(zw *zip.Writer, name, prefix string) error {
	a, ok, err := s.getUnlocked(name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("agent %q not found", name)
	}
	layout := layoutWithDefaults(a.Layout)
	export := agentExportJSON{
		Name:               name,
		ModelBinding:       a.ModelBinding,
		CredentialBindings: a.CredentialBindings,
		AcpBackend:         a.AcpBackend,
		MCP:                a.MCP,
		Env:                a.Env,
		Layout:             &layout,
		Capabilities:       a.Capabilities,
		Icon:               cloneAgentIcon(a.Icon),
		SchemaVersion:      AgentExportSchemaVersion,
		ExportedAt:         time.Now().UTC().Format(time.RFC3339),
	}
	meta, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		return err
	}
	metaHdr := &zip.FileHeader{Name: prefix + "agent.json", Method: zip.Store}
	w, err := zw.CreateHeader(metaHdr)
	if err != nil {
		return err
	}
	if _, err := w.Write(meta); err != nil {
		return err
	}

	work := filepath.Join(s.root, sanitize(name), profile.WorkDirName)
	if fi, err := os.Stat(work); err == nil && fi.IsDir() {
		err = filepath.WalkDir(work, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(work, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if rel == "" || strings.Contains(rel, "..") {
				return nil
			}
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			fw, err := zw.Create(prefix + rel)
			if err != nil {
				return err
			}
			_, err = fw.Write(body)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ImportZIP parses a ZIP export and writes the agent to disk.
func (s *AgentService) ImportZIP(raw []byte, targetName string, mode ImportZIPMode) (Agent, error) {
	return s.ImportZIPReader(bytes.NewReader(raw), int64(len(raw)), targetName, mode)
}

// ImportZIPReader validates the complete archive before applying any changes.
func (s *AgentService) ImportZIPReader(archive io.ReaderAt, size int64, targetName string, mode ImportZIPMode) (Agent, error) {
	if s.versions != nil {
		return editProfile(s, func(w *AgentService) (Agent, error) { return w.ImportZIPReader(archive, size, targetName, mode) })
	}
	if size > maxAgentZippedBytes {
		return Agent{}, profile.ErrAgentZIPBudget
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return Agent{}, lockErr
	}
	defer unlock()
	budget := &agentZIPBudget{maxEntries: maxAgentZIPEntries, remaining: maxAgentExpandedBytes}
	export, files, err := parseZipAgent(archive, size, "", 0, budget)
	if err != nil {
		return Agent{}, err
	}
	return s.applyAgentExport(export, files, targetName, mode)
}

// agentZIPEntryName selects the same files for preflight and extraction.
func agentZIPEntryName(raw, prefix string) (string, bool) {
	name := strings.TrimPrefix(filepath.ToSlash(raw), "./")
	if strings.HasSuffix(name, "/") {
		return "", false
	}
	if prefix != "" {
		return strings.CutPrefix(name, prefix)
	}
	// A single-agent import skips entries belonging to an installation bundle.
	return name, !strings.HasPrefix(name, "agents/")
}

// parseZipAgent reads agent.json + workspace files from a ZIP, optionally under prefix.
// maxFileBytes > 0 enforces a per-file workspace size cap.
func parseZipAgent(r io.ReaderAt, size int64, prefix string, maxFileBytes int, budget *agentZIPBudget) (agentExportJSON, []AgentFile, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return agentExportJSON{}, nil, errZIPInvalid(err)
	}
	prefix = strings.TrimPrefix(filepath.ToSlash(prefix), "./")
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	if budget != nil {
		if err := budget.checkDirectory(zr.File, prefix); err != nil {
			return agentExportJSON{}, nil, err
		}
	}

	var export agentExportJSON
	var files []AgentFile
	foundMeta := false

	for _, f := range zr.File {
		name, include := agentZIPEntryName(f.Name, prefix)
		if !include {
			continue
		}
		if name == "agent.json" {
			if foundMeta {
				return agentExportJSON{}, nil, apperr.New(http.StatusBadRequest, agentcodes.AgentJSONDuplicate, "the ZIP contains more than one agent.json", nil)
			}
			export, err = readAgentMetadata(f, budget)
			if err != nil {
				return agentExportJSON{}, nil, err
			}
			foundMeta = true
			continue
		}

		rel := safeRel(name)
		if rel == "" || strings.Contains(name, "..") || strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
			return agentExportJSON{}, nil, errZIPPath(f.Name)
		}
		body, err := readAgentZIPFile(f, name, maxFileBytes, budget)
		if err != nil {
			return agentExportJSON{}, nil, err
		}
		files = append(files, AgentFile{Path: rel, Content: string(body)})
	}

	if !foundMeta {
		return agentExportJSON{}, nil, apperr.New(http.StatusBadRequest, agentcodes.AgentJSONMissing, "the ZIP has no agent.json at its root", nil)
	}
	return export, files, nil
}

func readAgentMetadata(f *zip.File, budget *agentZIPBudget) (agentExportJSON, error) {
	var export agentExportJSON
	b, err := readAgentZIPFile(f, "agent.json", 0, budget)
	if err != nil {
		return agentExportJSON{}, err
	}
	if err := json.Unmarshal(b, &export); err != nil {
		return agentExportJSON{}, apperr.Wrap(err, http.StatusBadRequest, agentcodes.AgentJSONInvalid, "agent.json is invalid: "+err.Error(), map[string]any{"detail": err.Error()})
	}
	if export.SchemaVersion != AgentExportSchemaVersion {
		return agentExportJSON{}, agenterr.UnsupportedImportSchema(export.SchemaVersion, AgentExportSchemaVersion)
	}
	return export, nil
}

// applyAgentExport writes a parsed export to disk. Caller must hold the catalog lock.
func (s *AgentService) applyAgentExport(export agentExportJSON, files []AgentFile, targetName string, mode ImportZIPMode) (Agent, error) {
	targetName = strings.TrimSpace(targetName)
	if targetName == "" {
		return Agent{}, fmt.Errorf("target name is required")
	}
	switch mode {
	case ImportZIPCreate, ImportZIPOverwrite:
	default:
		return Agent{}, fmt.Errorf("invalid import mode %q", mode)
	}
	exists := s.Exists(targetName)
	if mode == ImportZIPCreate && exists {
		return Agent{}, fmt.Errorf("agent %q already exists", targetName)
	}
	if mode == ImportZIPOverwrite && !exists {
		return Agent{}, fmt.Errorf("agent %q not found", targetName)
	}

	safeName := sanitize(targetName)
	if safeName == "" {
		return Agent{}, fmt.Errorf("invalid agent name")
	}
	workRoot := filepath.Join(s.root, safeName, profile.WorkDirName)
	for _, f := range files {
		if _, err := underRoot(workRoot, f.Path); err != nil {
			return Agent{}, errZIPPath(f.Path)
		}
	}

	var layout AgentLayout
	if export.Layout != nil {
		layout = layoutWithDefaults(*export.Layout)
	} else {
		layout = layoutWithDefaults(AgentLayout{})
	}

	agent := Agent{
		Name:               targetName,
		CredentialBindings: export.CredentialBindings,
		AcpBackend:         export.AcpBackend,
		ModelBinding:       export.ModelBinding,
		Files:              files,
		MCP:                export.MCP,
		Env:                export.Env,
		Layout:             layout,
		Capabilities:       export.Capabilities,
		Icon:               cloneAgentIcon(export.Icon),
	}

	if err := s.saveUnlocked(agent); err != nil {
		return Agent{}, err
	}
	out, ok, err := s.getUnlocked(targetName)
	if err != nil {
		return Agent{}, err
	}
	if !ok {
		return Agent{}, fmt.Errorf("import succeeded but agent %q missing", targetName)
	}
	return out, nil
}

func errZIPInvalid(cause error) error {
	return apperr.Wrap(cause, http.StatusBadRequest, agentcodes.ZIPInvalid, "the ZIP is invalid or damaged", nil)
}

func errZIPPath(path string) error {
	return apperr.New(http.StatusBadRequest, agentcodes.ZIPPathInvalid, "the ZIP contains an invalid path: "+path, map[string]any{"path": path})
}

func errZIPRead(file string, cause error) error {
	return apperr.Wrap(cause, http.StatusBadRequest, agentcodes.ZIPReadFailed, fmt.Sprintf("cannot read %s: %v", file, cause), map[string]any{"file": file, "detail": cause.Error()})
}
