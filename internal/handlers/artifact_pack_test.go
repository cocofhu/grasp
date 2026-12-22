package handlers_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"github.com/cocofhu/grasp/internal/plugintest"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	artifactschema "github.com/cocofhu/grasp/internal/artifact/schema"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestPackSessionArtifacts(t *testing.T) {
	plugintest.Requires(t, "artifact")
	h := newHarness(t)
	now := time.Now()
	pngMagic := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	b64 := base64.StdEncoding.EncodeToString(pngMagic)

	h.db.Create(&conversationschema.Conversation{
		ID: "session-pack-1", UserID: "admin",
		Title: "给产物页加打包下载", CreatedAt: now,
	})
	h.db.Create(&artifactschema.Artifact{
		ID: "art-pack-md", SessionID: "session-pack-1",
		Name: "plan.json", Kind: "json", Content: `{"ok":true}`, SizeBytes: 10, CreatedAt: now,
	})
	h.db.Create(&artifactschema.Artifact{
		ID: "art-pack-img", SessionID: "session-pack-1",
		Name: "shot.png", Kind: "image", Content: b64, SizeBytes: len(b64), CreatedAt: now.Add(time.Second),
	})
	h.db.Create(&artifactschema.Artifact{
		ID: "art-pack-evil", SessionID: "session-pack-1",
		Name: "../escape/report.md", Kind: "markdown", Content: "safe", SizeBytes: 4, CreatedAt: now.Add(2 * time.Second),
	})

	t.Run("only the selected chat files, with images decoded", func(t *testing.T) {
		w := h.do("GET", "/api/conversations/session-pack-1/artifacts/pack", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("pack: %d %s", w.Code, w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/zip") {
			t.Fatalf("Content-Type = %q", ct)
		}
		cd := w.Header().Get("Content-Disposition")
		if !strings.Contains(cd, "artifacts.zip") {
			t.Fatalf("Content-Disposition = %q", cd)
		}
		if !strings.Contains(cd, "attachment") {
			t.Fatalf("Content-Disposition missing attachment: %s", cd)
		}
		want := map[string][]byte{
			"给产物页加打包下载/plan.json": []byte(`{"ok":true}`),
			"给产物页加打包下载/shot.png":  pngMagic,
			"给产物页加打包下载/report.md": []byte("safe"),
		}
		if got := archiveContents(t, w.Body); !reflect.DeepEqual(got, want) {
			t.Fatalf("archive contents %q, want %q", got, want)
		}
	})

	t.Run("missing chat 404", func(t *testing.T) {
		w := h.do("GET", "/api/conversations/ghost-session/artifacts/pack", nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("want 404, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("unauthenticated 401", func(t *testing.T) {
		w := h.doWithCookie("GET", "/api/conversations/session-pack-1/artifacts/pack", nil, "")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("want 401, got %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("empty chat still 200 zip", func(t *testing.T) {
		h.db.Create(&conversationschema.Conversation{
			ID: "session-pack-empty", UserID: "admin", CreatedAt: now,
		})
		w := h.do("GET", "/api/conversations/session-pack-empty/artifacts/pack", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("empty pack: %d %s", w.Code, w.Body.String())
		}
		zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if err != nil {
			t.Fatalf("zip: %v", err)
		}
		if len(zr.File) != 0 {
			t.Fatalf("empty chat zip members = %d", len(zr.File))
		}
	})
}

func archiveContents(t *testing.T, body *bytes.Buffer) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body.Bytes()), int64(body.Len()))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("zip members = %d, want 3", len(zr.File))
	}
	byName := map[string][]byte{}
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") {
			t.Fatalf("path traversal in zip member %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		byName[f.Name] = body
	}

	return byName
}
