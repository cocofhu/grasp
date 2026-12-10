package buildmanifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// The module manifest is split so that changes to different modules touch
// different files: ArchitectureFile holds layers, units of work and seams,
// and ModulesDir holds one <name>.json per module. Paths are relative to the
// server directory.
const (
	ArchitectureFile = "architecture.json"
	ModulesDir       = "modules"
	// LegacyModulesFile is the single-file manifest of older revisions and
	// small test fixtures. A server directory may not contain both layouts.
	LegacyModulesFile = "modules.json"
)

var moduleName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ModulesJSON returns the merged manifest of the server directory dir in
// fsys, as one JSON object with the global keys and a "modules" object keyed
// by module name, in the shape of the former server/modules.json.
func ModulesJSON(fsys fs.FS, dir string) ([]byte, error) {
	global, err := fs.ReadFile(fsys, path.Join(dir, ArchitectureFile))
	if errors.Is(err, fs.ErrNotExist) {
		return fs.ReadFile(fsys, path.Join(dir, LegacyModulesFile))
	}
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(fsys, path.Join(dir, LegacyModulesFile)); err == nil {
		return nil, fmt.Errorf("%s: remove it; module manifests live in %s/ and %s", LegacyModulesFile, ModulesDir, ArchitectureFile)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(global, &top); err != nil {
		return nil, fmt.Errorf("decode %s: %w", ArchitectureFile, err)
	}
	if _, ok := top["modules"]; ok {
		return nil, fmt.Errorf("%s: declare each module in %s/<name>.json", ArchitectureFile, ModulesDir)
	}
	entries, err := fs.ReadDir(fsys, path.Join(dir, ModulesDir))
	if err != nil {
		return nil, err
	}
	modules := make(map[string]json.RawMessage, len(entries))
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if entry.IsDir() || !ok || !moduleName.MatchString(name) {
			return nil, fmt.Errorf("%s/%s: expected only <name>.json module manifests", ModulesDir, entry.Name())
		}
		data, err := fs.ReadFile(fsys, path.Join(dir, ModulesDir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if !json.Valid(data) || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
			return nil, fmt.Errorf("%s/%s: expected a JSON object", ModulesDir, entry.Name())
		}
		modules[name] = json.RawMessage(data)
	}
	top["modules"], err = json.Marshal(modules)
	if err != nil {
		return nil, err
	}
	return json.Marshal(top)
}
