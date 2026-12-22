package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
)

func TestUploadHelperOnlyReadsItsGrantedChat(t *testing.T) {
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp/sessions/allowed" || r.Header.Get("Authorization") != "Bearer allowed" {
			t.Error("wrong session credentials")
		}
		received.Add(1)
		_, _ = w.Write([]byte(`{"result":{"isError":false}}`))
	}))
	defer srv.Close()
	platform := []MCPServerSpec{{Name: agentcapabilities.GraspToolMCP, URL: srv.URL + "/mcp/sessions/allowed", Headers: map[string]string{"Authorization": "Bearer allowed"}}}
	allowed, denied := t.TempDir(), t.TempDir()
	image := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(image, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(home string, tool string, want bool) {
		t.Helper()
		if err := ConfigureImageUpload(home, platform, []string{tool}); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(home, uploadGrant))
		if want && (err != nil || info.Mode().Perm() != 0600) || !want && !os.IsNotExist(err) {
			t.Fatalf("unexpected upload grant, expected=%v", want)
		}
		cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "seedhelpers/artifact-upload", image)
		cmd.Env = []string{"CONFIG_ROOT=" + home, "GRASP_ARTIFACT_URL=" + srv.URL, "GRASP_ARTIFACT_TOKEN=unexpected"}
		if data, err := cmd.CombinedOutput(); (err == nil) != want {
			t.Fatalf("helper status: %v, %s", err, data)
		}
	}
	check(allowed, "upload_image_artifact", true)
	check(denied, "write_artifact", false)
	check(allowed, "get_history", false)
	if received.Load() != 1 {
		t.Fatal("missing or unauthorized upload")
	}
}
