package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"sandbox-gateway/internal/driver"
)

// Only project workloads have a Server-managed checkout. Initial creation
// and a transport reconnect must not interrupt shared project access.
func requireWorkspaceRestore(spec *driver.Spec) {
	if spec.Env["GRASP_PROJECT_RUNTIME"] == "1" {
		spec.RestoreRevision = workspaceRevision(rand.Text())
	}
}

// The writer leaves the Gateway only in the successful claim response.
func workspaceRevision(writer string) string {
	sum := sha256.Sum256([]byte(writer))
	return hex.EncodeToString(sum[:])
}

// A new database lease takes over an interrupted restore by exchanging the
// observed revision for a new SSH-only writer. A delayed exchange cannot
// displace its successor. Commit consumes that writer after validation.
func (s *SandboxService) WorkspaceRestore(ctx context.Context, id, launch, root, revision, writer string) (string, error) {
	guard, err := s.acquire(ctx, id, true)
	if err != nil {
		return "", err
	}
	defer guard.Release()
	ctx = guard.Context
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return "", err
	}
	spec, err := s.specForStart(sb)
	if err != nil || spec.RestoreRevision == "" || spec.WorkspaceDir != root || binding(spec.Env) != launch ||
		!s.RunnerOnline(ctx, id, spec.RestoreRevision) {
		return "", errors.New("workspace restore is no longer current")
	}
	grant, err := exchangeWorkspaceWriter(&spec, revision, writer)
	if err != nil {
		return "", err
	}
	if err := saveSpec(sb, spec); err != nil {
		return "", err
	}
	if err := s.store.Save(ctx, sb); err != nil {
		return "", err
	}
	return grant, nil
}

func exchangeWorkspaceWriter(spec *driver.Spec, revision, writer string) (string, error) {
	switch {
	case spec.RestoreRevision == "":
		return "", errors.New("workspace restore already confirmed")
	case writer == "" && revision == spec.RestoreRevision:
		grant := rand.Text()
		spec.RestoreRevision = workspaceRevision(grant)
		return grant, nil
	case revision == "" && writer != "" && workspaceRevision(writer) == spec.RestoreRevision:
		spec.RestoreRevision = ""
		return "", nil
	default:
		return "", errors.New("workspace writer changed")
	}
}
