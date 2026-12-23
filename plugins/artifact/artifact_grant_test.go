package artifact

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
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
	platform := []gateway.MCPServerSpec{{Name: grants.GraspToolMCP, URL: srv.URL + "/mcp/sessions/allowed", Headers: map[string]string{"Authorization": "Bearer allowed"}}}
	allowed, denied := t.TempDir(), t.TempDir()
	image := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(image, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(home string, tool string, want bool) {
		t.Helper()
		if err := gateway.ConfigureImageUpload(home, platform, []string{tool}); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(home, ".grasp-upload.json"))
		if want && (err != nil || info.Mode().Perm() != 0600) || !want && !os.IsNotExist(err) {
			t.Fatalf("unexpected upload grant, expected=%v", want)
		}
		cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "assets/artifact-upload", image)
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

func TestArtifactUploadScriptDoesNotCallWriteArtifactImage(t *testing.T) {
	t.Parallel()
	if strings.Contains(artifactUploadScript, `"name": "write_artifact"`) {
		t.Fatal("artifact-upload must not call write_artifact")
	}
	if strings.Contains(artifactUploadScript, "kind\": \"image\"") ||
		strings.Contains(artifactUploadScript, "kind=image") {
		t.Fatal("artifact-upload must not pass kind=image to write_artifact")
	}
	if !strings.Contains(artifactUploadScript, "upload_image_artifact") {
		t.Fatal("artifact-upload must call upload_image_artifact")
	}
}

func TestUploadHelperHasNoHardcodedSPAHosts(t *testing.T) {
	for _, part := range []string{"rewrite_spa_mcp_url", "_SPA_MCP_HOSTS = {}"} {
		if !strings.Contains(artifactUploadScript, part) {
			t.Fatalf("missing %q", part)
		}
	}
	for _, host := range []string{"k3s" + ".cc", "registry." + "cocofhu", "spa." + "example.com", "api." + "example.com"} {
		if strings.Contains(artifactUploadScript, host) {
			t.Fatalf("hardcoded host %s", host)
		}
	}
}
