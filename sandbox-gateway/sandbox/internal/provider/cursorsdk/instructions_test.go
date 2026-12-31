package cursorsdk

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"backend/internal/provider"
)

// Run the actual Node bridge. A provider double checks what the SDK sees on
// both create and resume, including a new configuration after a reconnect.
func TestCursorInstructionsOnCreateAndResume(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires node")
	}
	c := installFake(t)
	c.Node = node
	const sdk = `
const fs = require("node:fs");
const path = require("node:path");
exports.Cursor = {models: {list: () => JSON.parse(fs.readFileSync(process.env.GRASP_FAKE_CURSOR_MODELS))}};
function check(opts, agentId) {
  const {cwd, dirs} = opts.local;
  if (cwd !== process.cwd()) throw new Error("changed cwd");
  if (agentId === "empty") {
    if (dirs !== undefined) throw new Error("left stale instructions");
  } else {
    if (dirs?.length !== 1 || fs.readdirSync(dirs[0]).join() !== "AGENTS.md") throw new Error("exposed extras");
    if (fs.readFileSync(path.join(dirs[0], "AGENTS.md"), "utf8") !== agentId) throw new Error("stale instructions");
  }
  return {agentId};
}
exports.Agent = {create: opts => check(opts,"created"), resume: (id,opts) => check(opts,id)};
`
	if err := os.WriteFile(filepath.Join(c.SDKDir, "node_modules", "@cursor", "sdk", "index.js"), []byte(sdk), 0600); err != nil {
		t.Fatal(err)
	}
	home, cwd := t.TempDir(), t.TempDir()
	root := filepath.Join(home, ".cursor")
	t.Setenv("HOME", home)
	t.Setenv("CONFIG_ROOT", root)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "mcp.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"created", "resumed", "empty"} {
		path := filepath.Join(root, "AGENTS.md")
		if id == "empty" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		opts := provider.OpenOptions{Cwd: cwd, Model: "gpt-5.5"}
		if id != "created" {
			opts.ResumeSessionID = id
		}
		s, _ := open(t, c, opts)
		if s.SessionID() != id || s.CWD() != cwd {
			t.Fatalf("unexpected session %q %q", s.SessionID(), s.CWD())
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(s.proc.instructionsDir); !os.IsNotExist(err) {
			t.Fatal("instructions retained after close", err)
		}
	}
}

func TestCursorRejectsNonFileInstructions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "AGENTS.md")
	if err := os.Symlink("mcp.json", path); err != nil {
		t.Fatal(err)
	}
	if _, err := stageInstructions(root); err == nil {
		t.Fatal("followed a link")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := stageInstructions(root); err == nil {
		t.Fatal("accepted directory")
	}
}
