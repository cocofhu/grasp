package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"backend/internal/projectchat"
	"backend/internal/service"
)

func TestStandaloneChatPageRequiresStandaloneRuntime(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "static"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "static/app.js"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("standalone"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	chats := service.NewChatManager()
	defer chats.Close()
	standalone := New(&Dependencies{Chats: chats, WebRoot: root})
	project := New(&Dependencies{Project: &projectchat.Manager{}, WebRoot: root})
	check := func(handler http.Handler, path string, status int) {
		t.Helper()
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, path, nil))
		if out.Code != status || (status == http.StatusOK && out.Body.String() != "standalone") {
			t.Fatalf("%s returned %d: %s", path, out.Code, out.Body.String())
		}
	}
	for _, path := range []string{"/", "/assets/app.js", "/deep/link"} {
		check(standalone, path, http.StatusOK)
		check(project, path, http.StatusNotFound)
	}
	check(project, "/api/chats", http.StatusNotFound)
}
