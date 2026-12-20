package resident

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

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

func TestPreviewLanguageBelongsToSession(t *testing.T) {
	db := newTestDB(t)
	for _, language := range []lang.Tag{lang.EN, lang.ZH} {
		row := conversationschema.Conversation{ID: string(language), SandboxID: 1, AgentLanguage: string(language)}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if got := sandboxops.PreviewAgentLanguage(db, row.ID); got != language {
			t.Fatalf("language=%q", got)
		}
	}
}
