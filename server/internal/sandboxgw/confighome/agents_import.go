package confighome

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const agentsImport = "@AGENTS.md"

// writeAgentsImport makes a tool that only reads its own memory file load the
// Agent's AGENTS.md. An Agent-authored memory file keeps its content and gains
// the import as its last line.
func writeAgentsImport(dir, name string) error {
	if name != filepath.Base(name) || name == "AGENTS.md" {
		return fmt.Errorf("invalid memory file %q", name)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read Agent instructions: %w", err)
	}
	path := filepath.Join(dir, name)
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read %s: %w", name, err)
	}
	for line := range strings.SplitSeq(string(existing), "\n") {
		if strings.TrimSpace(line) == agentsImport {
			return nil
		}
	}
	body := strings.TrimRight(string(existing), "\r\n")
	if body != "" {
		body += "\n\n"
	}
	return os.WriteFile(path, []byte(body+agentsImport+"\n"), 0o644)
}
