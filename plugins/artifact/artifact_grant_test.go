package artifact

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUploadHelperRequiresExplicitAccess(t *testing.T) {
	home := t.TempDir()
	image := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(image, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "assets/artifact-upload", image)
	cmd.Env = []string{"CONFIG_ROOT=" + home}
	if err := cmd.Run(); err == nil {
		t.Fatal("helper accepted a missing grant")
	}
	if _, err := os.Stat(filepath.Join(home, ".grasp-upload.json")); !os.IsNotExist(err) {
		t.Fatal("persistent upload grant")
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
