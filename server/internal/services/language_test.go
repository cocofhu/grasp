package services

import (
	"errors"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

func hasCode(err error, code apperr.Code) bool {
	var coded *apperr.Error
	return errors.As(err, &coded) && coded.Code == code
}

func TestFailureTextRendersInTheRecordLanguage(t *testing.T) {
	const maxFailureText = 500
	err := prompts.NewError(prompts.StatusCleanupPending, prompts.Args{"Detail": errSandboxNotRunning("stopped")})
	if got, want := prompts.StoredFailureText(lang.EN, err), "Cleaning up resources did not finish and will be retried: The sandbox container is not running (status: stopped)."; got != want {
		t.Fatalf("en = %q, want %q", got, want)
	}
	if got, want := prompts.StoredFailureText(lang.ZH, err), "资源清理未完成，将自动重试：沙箱容器不在运行（状态：stopped）"; got != want {
		t.Fatalf("zh = %q, want %q", got, want)
	}
	if prompts.StoredFailureText(lang.EN, nil) != "" {
		t.Fatal("no failure renders empty")
	}
	long := prompts.StoredFailureText(lang.ZH, errors.New(strings.Repeat("长", maxFailureText)))
	if len(long) > maxFailureText || !utf8.ValidString(long) {
		t.Fatalf("cut %d bytes, valid=%v", len(long), utf8.ValidString(long))
	}
}

func TestSandboxLanguageFollowsTheAgentItServes(t *testing.T) {
	db := newTestDB(t)
	s := NewSandboxService(db, nil, nil, nil, SandboxOptions{}, nil)
	graph := models.Graph{Nodes: []models.Node{
		{ID: "en", Type: "agent", Language: "en"},
		{ID: "zh", Type: "agent", Language: "zh-CN"},
		{ID: "gate", Type: "human_gate"},
	}}
	rows := []any{
		&models.SoloSession{ID: "solo-en", AgentLanguage: "en"},
		&models.Run{ID: "mixed", Graph: graph},
		&models.Run{ID: "english", Graph: models.Graph{Nodes: graph.Nodes[:1]}},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		row  models.Sandbox
		want lang.Tag
	}{
		"solo session":        {models.Sandbox{Purpose: models.SandboxPurposeSolo, ThreadID: "solo-en"}, lang.EN},
		"missing solo":        {models.Sandbox{Purpose: models.SandboxPurposeSolo, ThreadID: "gone"}, lang.ZH},
		"run node":            {models.Sandbox{RunID: "mixed", NodeID: "en"}, lang.EN},
		"shared, agreed":      {models.Sandbox{RunID: "english"}, lang.EN},
		"shared, disagreeing": {models.Sandbox{RunID: "mixed"}, lang.ZH},
		"missing run":         {models.Sandbox{RunID: "gone", NodeID: "en"}, lang.ZH},
	} {
		if got := s.rowLanguage(residentRecord(&tc.row)); got != tc.want {
			t.Errorf("%s: language %q, want %q", name, got, tc.want)
		}
		preview := sandboxops.PreviewAgentLanguage(db, tc.row.Purpose == models.SandboxPurposeSolo, tc.row.ThreadID, tc.row.RunID, tc.row.NodeID)
		if preview != tc.want {
			t.Errorf("%s: preview language %q, want %q", name, preview, tc.want)
		}
	}
	if got := sandboxops.PreviewAgentLanguage(nil, false, "", "english", "en"); got != lang.Default {
		t.Fatalf("preview without a database returned %q", got)
	}
}
