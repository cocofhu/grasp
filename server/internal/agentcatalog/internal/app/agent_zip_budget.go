package app

import (
	"archive/zip"
	"io"
	"math"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
)

const (
	maxAgentZippedBytes      = WorkspaceAgentsBundleMaxBytes
	maxAgentExpandedBytes    = 128 << 20
	maxAgentZIPEntries       = 4096
	maxAgentZIPMetadataBytes = 2 << 20
	// AgentZIPMaxRequestBytes includes space for the multipart envelope.
	AgentZIPMaxRequestBytes = maxAgentZippedBytes + 1<<20
)

var ErrAgentZIPBudget = apperr.New(http.StatusRequestEntityTooLarge, apperr.AgentZIPBudgetExceeded,
	"the Agent ZIP exceeds the import resource limits", nil)

type agentZIPBudget struct {
	maxEntries int
	remaining  int64
}

// checkDirectory rejects oversized archives before opening any entry.
// The reader still enforces the budget against the actual bytes returned.
func (b agentZIPBudget) checkDirectory(files []*zip.File, prefix string) error {
	if len(files) > b.maxEntries {
		return ErrAgentZIPBudget
	}
	remaining := uint64(b.remaining)
	for _, file := range files {
		name, include := agentZIPEntryName(file.Name, prefix)
		if !include {
			continue
		}
		size := file.UncompressedSize64
		if size > remaining || (name == "agent.json" && size > maxAgentZIPMetadataBytes) {
			return ErrAgentZIPBudget
		}
		remaining -= size
	}
	return nil
}

func readAgentZIPFile(file *zip.File, name string, maxFileBytes int, budget *agentZIPBudget) ([]byte, error) {
	limit := int64(math.MaxInt64 - 1)
	if maxFileBytes > 0 {
		limit = int64(maxFileBytes)
	}
	if budget != nil {
		limit = min(limit, budget.remaining)
		if name == "agent.json" {
			limit = min(limit, maxAgentZIPMetadataBytes)
		}
	}
	if file.UncompressedSize64 > uint64(limit) {
		return nil, agentZIPEntryBudgetError(name, budget)
	}
	stream, err := file.Open()
	if err != nil {
		return nil, errZIPRead(file.Name, err)
	}
	body, err := io.ReadAll(io.LimitReader(stream, limit+1))
	_ = stream.Close()
	if err != nil {
		return nil, errZIPRead(file.Name, err)
	}
	if int64(len(body)) > limit {
		return nil, agentZIPEntryBudgetError(name, budget)
	}
	if budget != nil {
		budget.remaining -= int64(len(body))
	}
	return body, nil
}

func agentZIPEntryBudgetError(name string, budget *agentZIPBudget) error {
	if budget != nil {
		return ErrAgentZIPBudget
	}
	return apperr.New(http.StatusBadRequest, apperr.WorkspaceFileTooLarge,
		"workspace file "+name+" exceeds the 1 MiB limit", map[string]any{"file": name})
}
