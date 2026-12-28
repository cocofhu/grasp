package service

import (
	"encoding/json"
	"errors"
	"path"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/link"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
)

// ErrWorkspaceDir rejects ambiguous paths before a workload is persisted.
var ErrWorkspaceDir = errors.New("workspaceDir must be an absolute path below / without . or .. components and distinct from the source directory")

var errInvalidSpec = errors.New("missing or invalid saved sandbox specification")

func cleanWorkspaceDir(dir string) (string, error) {
	if !path.IsAbs(dir) || strings.ContainsRune(dir, '\x00') {
		return "", ErrWorkspaceDir
	}
	for part := range strings.SplitSeq(dir, "/") {
		if part == "." || part == ".." {
			return "", ErrWorkspaceDir
		}
	}
	dir = path.Clean(dir)
	if dir == "/" || dir == driver.SourceDir(dir) {
		return "", ErrWorkspaceDir
	}
	return dir, nil
}

func matchesRecord(sb *models.Sandbox, spec driver.Spec) bool {
	resources := driver.Resources{CPUCores: sb.CPUCores, MemoryMB: sb.MemoryMB, DiskGi: sb.DiskGi}
	return spec.ID != "" && spec.ID == sb.ID && spec.Image != "" && spec.Image == sb.Image &&
		spec.Resources == resources
}

// Preparation preserves the original spec, including any older unconfirmed
// generation, until issuing a replacement becomes possible.
type reinstallPreparation struct {
	ID             string `json:"id"`
	PreviousStatus string `json:"previousStatus"`
}

type savedSpec struct {
	driver.Spec
	Preparing *reinstallPreparation `json:"preparing,omitempty"`
	// Only a previously running launch can wait past the provisioning deadline.
	ReadinessBinding string `json:"readinessBinding,omitempty"`
}

func saveSpec(sb *models.Sandbox, spec driver.Spec) error {
	return saveIntent(sb, spec, nil)
}

func saveIntent(sb *models.Sandbox, spec driver.Spec, prep *reinstallPreparation) error {
	return saveLaunch(sb, savedSpec{Spec: spec, Preparing: prep})
}

func saveLaunch(sb *models.Sandbox, intent savedSpec) error {
	if !matchesRecord(sb, intent.Spec) {
		return errInvalidSpec
	}
	intent.Env, intent.Labels = nil, nil // These inputs have their own authoritative columns.
	data, err := json.Marshal(intent)
	if err == nil {
		sb.SpecJSON = string(data)
	}
	return err
}

// loadSpec never reconstructs a workload from live resources or current
// defaults. Validate the record before releasing or replacing any resources.
func loadSpec(sb *models.Sandbox) (driver.Spec, error) {
	var spec driver.Spec
	if err := json.Unmarshal([]byte(sb.SpecJSON), &spec); err != nil || !matchesRecord(sb, spec) {
		return driver.Spec{}, errInvalidSpec
	}
	dir, err := cleanWorkspaceDir(spec.WorkspaceDir)
	if err != nil || dir != spec.WorkspaceDir {
		return driver.Spec{}, errInvalidSpec
	}
	spec.Env, err = sb.Env()
	if err != nil {
		return driver.Spec{}, errInvalidSpec
	}
	spec.Labels, err = sb.Labels()
	if err != nil {
		return driver.Spec{}, errInvalidSpec
	}
	if binding(spec.Env) == "" || spec.Env[link.InstanceEnv] != spec.ID || spec.Env[link.PoolEnv] != spec.Labels["grasp.gateway.id"] || link.ValidateGateway(spec.Env[link.GatewayEnv]) != nil {
		return driver.Spec{}, errInvalidSpec
	}
	if workspace, supplied := spec.Env["WORKSPACE_DIR"]; supplied && workspace != dir {
		return driver.Spec{}, errInvalidSpec
	}
	return spec, nil
}

func (s *SandboxService) specForStart(sb *models.Sandbox) (driver.Spec, error) {
	if err := s.checkNamespace(sb); err != nil {
		return driver.Spec{}, err
	}
	spec, err := loadSpec(sb)
	if err != nil {
		return driver.Spec{}, err
	}
	if spec.Env[link.PoolEnv] != s.cfg.Pool.ID {
		return driver.Spec{}, errInvalidSpec
	}
	if err := s.cfg.Resources.ValidateSaved(sb.Image, sb.CPUCores, sb.MemoryMB, sb.DiskGi); err != nil {
		return driver.Spec{}, err
	}
	return spec, nil
}

// RecoveryMetadata exposes the saved workspace and labels without exposing
// credentials from the environment or the configuration bundle.
type RecoveryMetadata struct {
	RestoreRevision string `json:"-"`
	RuntimeBinding  string
	WorkspaceDir    string
	Labels          map[string]string
	EnvKeys         []string
}

// SavedMetadata reads the same validated specification used by lifecycle operations.
func SavedMetadata(sb *models.Sandbox) (RecoveryMetadata, error) {
	spec, err := loadSpec(sb)
	if err != nil {
		return RecoveryMetadata{}, err
	}
	keys := make([]string, 0, len(spec.Env))
	for key := range spec.Env {
		switch key {
		case link.GenerationEnv, link.RunnerCAEnv, link.RunnerKeyEnv, link.GatewayEnv, link.InstanceEnv, link.PoolEnv:
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return RecoveryMetadata{RestoreRevision: spec.RestoreRevision, RuntimeBinding: binding(spec.Env), WorkspaceDir: spec.WorkspaceDir, Labels: spec.Labels, EnvKeys: keys}, nil
}
