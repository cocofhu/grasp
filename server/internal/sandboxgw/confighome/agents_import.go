package confighome

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const agentsImport = "@AGENTS.md"

// AgentsImportState travels with the initial inject tar so a later SSH overlay
// can distinguish seeded files from changes made inside the sandbox.
const AgentsImportState = ".grasp-agents-import.json"

type importState struct {
	Agents string `json:"agents"`
	Name   string `json:"name,omitempty"`
	Memory string `json:"memory,omitempty"`
	// A nil ending means the memory file did not exist before the import.
	Ending    *string `json:"ending,omitempty"`
	Prepended bool    `json:"prepended,omitempty"`
}

// Only standalone imports in Markdown prose count. Let the block parser
// handle indented code, fence lengths, info strings and both fence styles.
func hasAgentsImport(src []byte) bool {
	if !bytes.Contains(src, []byte(agentsImport)) {
		return false
	}
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	for block := doc.FirstChild(); block != nil; block = block.NextSibling() {
		if block.Kind() != ast.KindParagraph {
			continue
		}
		lines := block.Lines()
		for i := 0; i < lines.Len(); i++ {
			line := lines.At(i)
			if string(bytes.TrimSpace(line.Value(src))) == agentsImport {
				return true
			}
		}
	}
	return false
}

// writeAgentsImport makes a tool that only reads its own memory file load the
// Agent's AGENTS.md. An Agent-authored memory file keeps its content and gains
// a standalone import outside of code examples.
func writeAgentsImport(dir, name string) error {
	if name != filepath.Base(name) || name == "AGENTS.md" || name == AgentsImportState {
		return fmt.Errorf("invalid memory file %q", name)
	}
	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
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
	state := importState{Agents: fmt.Sprintf("%x", sha256.Sum256(agents))}
	if !hasAgentsImport(existing) {
		body := strings.TrimRight(string(existing), "\r\n")
		if err == nil {
			ending := string(existing[len(body):])
			state.Ending = &ending
		}
		if body != "" {
			body += "\n\n"
		}
		generated := []byte(body + agentsImport + "\n")
		if len(existing) > 0 && !hasAgentsImport(generated) {
			// An unterminated fence would swallow even the appended import.
			generated = append([]byte(agentsImport+"\n\n"), existing...)
			state.Prepended = true
		}
		if err := os.WriteFile(path, generated, 0o644); err != nil {
			return err
		}
		state.Name = name
		state.Memory = fmt.Sprintf("%x", sha256.Sum256(generated))
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, AgentsImportState), data, 0o600)
}
