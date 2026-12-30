package sandboxops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Exercise the same materialization and archive boundary as a real launch.
// The Agent only grants get_history and has no user-defined platform server.
func TestPlatformStdioArchives(t *testing.T) {
	for _, chat := range []string{"one", "two", "revoked"} {
		t.Run(chat, func(t *testing.T) {
			profile := t.TempDir()
			if err := os.WriteFile(filepath.Join(profile, "config.toml"), []byte("[mcp_servers.grasp-tool]\nurl='http://stale'\nbearer_token='stale'\nrequired=true\ndisabled_tools=['send_artifact']\n"), 0600); err != nil {
				t.Fatal(err)
			}
			servers := []gateway.MCPServerSpec{{Name: "third-party", Command: "unrelated"}}
			var caps *grants.AgentCapabilities
			if chat != "revoked" {
				caps = &grants.AgentCapabilities{Tools: []string{"get_history"}}
			}
			specs := residentMCP(servers, nil, nil, caps)
			dir, err := gateway.BuildConfigHome(gateway.ConfigHomeSpec{MCP: specs, WorkDirSrc: profile, Backends: []clicatalog.Backend{clicatalog.BackendCodex, clicatalog.BackendOpenCode}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.RemoveAll(dir) }()
			archive, err := gateway.PackConfigHomeTarGz(dir)
			if err != nil {
				t.Fatal(err)
			}
			if (len(specs) == 2) != (caps != nil) {
				t.Fatal("incorrect grant")
			}
			checkPlatformArchive(t, archive, caps != nil)
		})
	}
}

func checkPlatformArchive(t *testing.T, archive []byte, granted bool) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	r := tar.NewReader(gz)
	want := map[string]bool{"mcp.json": true, "opencode.json": true, "config.toml": true}
	for {
		entry, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(entry.Name)
		if !want[name] {
			continue
		}
		delete(want, name)
		raw, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		checkPlatformConfig(t, name, string(raw), granted)
	}
	if len(want) != 0 {
		t.Fatal("incomplete configuration archive")
	}
}

func checkPlatformConfig(t *testing.T, name, text string, granted bool) {
	t.Helper()
	platformCount := 0
	if granted {
		platformCount = 1
	}
	if !strings.Contains(text, "third-party") || strings.Contains(text, "stale") || strings.Contains(text, "/mcp/sessions/") || strings.Contains(text, "Authorization") {
		t.Fatalf("%s lost a third-party entry or exposed platform material", name)
	}
	for _, key := range []string{"grasp-tool", "grasp-runner", "--stdio"} {
		if strings.Count(text, key) != platformCount {
			t.Fatalf("%s has unexpected %s count", name, key)
		}
	}
	if name == "config.toml" && (strings.Contains(text, "disabled_tools") != granted || strings.Contains(text, "send_artifact") != granted) {
		t.Fatal("explicit tool policy lost")
	}
}
