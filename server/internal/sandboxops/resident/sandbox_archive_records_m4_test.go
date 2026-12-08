package resident

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"gorm.io/gorm"
)

func TestM4SandboxArchiveRecordContract(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	docker := &dockerState{}
	service := newSandboxService(t, db, docker)

	const run, first, second = "archived-run", "archive-box-a", "archive-box-b"
	if archived, note := service.ArchiveRunSandboxLogs(ctx, run); archived != 0 || note != prompts.RunFailureLogNoSandbox {
		t.Fatalf("without records: archived=%d note=%q", archived, note)
	}
	if _, err := service.ReadSandboxArchivedLog(first); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing archive error = %v", err)
	}
	rows := []models.Sandbox{
		{Name: second, RunID: run, NodeID: "second", Profile: "beta", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning},
		{Name: first, RunID: run, NodeID: "first", Profile: "alpha", Purpose: models.SandboxPurposeRun, Status: models.SandboxStatusRunning},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	docker.setStatus(first, "running")
	docker.setStatus(second, "running")
	if archived, note := service.ArchiveRunSandboxLogs(ctx, run); archived != 0 || note != prompts.RunFailureLogEmpty {
		t.Fatalf("without output: archived=%d note=%q", archived, note)
	}

	docker.fg.SetLogs(first, "first archived output\n")
	docker.fg.SetLogs(second, "second archived output\n")
	if archived, note := service.ArchiveRunSandboxLogs(ctx, run); archived != 2 || note != "" {
		t.Fatalf("with output: archived=%d note=%q", archived, note)
	}
	logs := service.RunSandboxLogs(run)
	if len(logs) != 2 || logs[0].Name != first || logs[0].Profile != "alpha" ||
		logs[0].RunID != run || logs[0].NodeID != "first" || logs[1].Name != second {
		t.Fatalf("ordered and attributed archives = %#v", logs)
	}
	firstID, firstCreated := logs[0].ID, logs[0].CreatedAt

	// An empty or unavailable provider response leaves the previously read
	// archive visible even when the guest has already exited.
	docker.fg.SetLogs(second, " \n")
	docker.fg.SetLogs(first, strings.Repeat("界", 100_000)+"final line\n")
	if archived, note := service.ArchiveRunSandboxLogs(ctx, run); archived != 2 || note != "" {
		t.Fatalf("archive replacement: archived=%d note=%q", archived, note)
	}
	trimmed, err := service.ReadSandboxArchivedLog(first)
	const lastLine, marker = "final line\n", "…(truncated)…\n"
	wantTail := marker + strings.Repeat("界", (256*1024-len(lastLine))/len("界")) + lastLine
	if err != nil || !utf8.ValidString(trimmed) || trimmed != wantTail {
		t.Fatalf("archived tail bytes=%d valid UTF-8=%t err=%v", len(trimmed), utf8.ValidString(trimmed), err)
	}
	if output, err := service.ReadSandboxArchivedLog(second); err != nil || output != "second archived output\n" {
		t.Fatalf("prior nonempty archive = %q, %v", output, err)
	}
	logs = service.RunSandboxLogs(run)
	if len(logs) != 2 || logs[0].ID != firstID || !logs[0].CreatedAt.Equal(firstCreated) {
		t.Fatalf("archive replacement changed persisted identity")
	}

	docker.fg.FailLogs = true
	if archived, note := service.ArchiveRunSandboxLogs(ctx, run); archived != 2 || note != "" {
		t.Fatalf("gateway outage with prior archives: archived=%d note=%q", archived, note)
	}
	if output, err := service.ReadSandboxArchivedLog(first); err != nil || output != trimmed {
		t.Fatalf("gateway outage overwrote the prior sandbox archive")
	}
}
