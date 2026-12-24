package handlers_test

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactReadError(t *testing.T) {
	h := newHarness(t)
	const url = "/api/artifacts?page=1&pageSize=20"
	if !plugintest.Selected("artifact") {
		if got := h.do("GET", url, nil); got.Code != 404 {
			t.Fatalf("unexpected route without the artifact plugin: %d", got.Code)
		}
		return
	}
	seedArtifactContractRows(t, h, &conversationschema.Conversation{ID: "list-session", UserID: "admin"}, &artifactschema.Artifact{ID: "list-doc", SessionID: "list-session", Name: "report.txt", Kind: "text", Content: "report"})
	if w := h.do("GET", url, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "list-doc") {
		t.Fatalf("fixture %d %s", w.Code, w.Body.String())
	}
	faults := 0
	if err := h.db.Callback().Row().Before("gorm:row").Register("regression:unavailable", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			faults++
			_ = tx.AddError(errors.New("artifact scan unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "&groupBy=session"} {
		prev := faults
		got := h.do("GET", url+suffix, nil)
		if faults == prev {
			t.Fatal("fixture failed to inject a storage error")
		}
		if got.Code != 503 || !strings.Contains(got.Body.String(), `"id":"Kernel.Unavailable"`) {
			t.Errorf("expected service unavailable, got %d %s", got.Code, got.Body.String())
		}
	}
}
