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

// GeneratedMemoryFile identifies a memory file created solely for the import.
// An authored file (even an empty one) must still be deployed as supplied.
func GeneratedMemoryFile(dir string) (name, agentsDigest string, err error) {
	data, err := os.ReadFile(filepath.Join(dir, AgentsImportState))
	if os.IsNotExist(err) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	var state importState
	if err := json.Unmarshal(data, &state); err != nil {
		return "", "", err
	}
	if state.Ending != nil || (state.Name != "CLAUDE.md" && state.Name != "CODEBUDDY.md") {
		return "", "", nil
	}
	return state.Name, state.Agents, nil
}

// Only standalone imports in Markdown prose count. Paragraph source lines
// include multiline code spans, whose text belongs to the span itself.
func hasAgentsImport(src []byte) bool {
	if !bytes.Contains(src, []byte(agentsImport)) {
		return false
	}
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	for block := doc.FirstChild(); block != nil; block = block.NextSibling() {
		if block.Kind() != ast.KindParagraph {
			continue
		}
		for child := block.FirstChild(); child != nil; child = child.NextSibling() {
			node, ok := child.(*ast.Text)
			if !ok || !bytes.Contains(node.Value(src), []byte(agentsImport)) {
				continue
			}
			// An adjacent inline element can make a text node look like a
			// standalone directive. Check the whole physical line as well.
			start := bytes.LastIndexByte(src[:node.Segment.Start], '\n') + 1
			line, _, _ := bytes.Cut(src[start:], []byte{'\n'})
			if string(bytes.TrimSpace(line)) == agentsImport {
				return true
			}
		}
	}
	return false
}

// MergeAgentsImport plans the same edit for an Agent source file and a
// sandbox-local file. A nil result means an active import already exists.
func MergeAgentsImport(existing []byte) (generated []byte, prepended bool) {
	if hasAgentsImport(existing) {
		return nil, false
	}
	body := strings.TrimRight(string(existing), "\r\n")
	if body != "" {
		body += "\n\n"
	}
	generated = []byte(body + agentsImport + "\n")
	if len(existing) > 0 && !hasAgentsImport(generated) {
		// An unterminated fence would swallow even the appended import.
		return append([]byte(agentsImport+"\n\n"), existing...), true
	}
	return generated, false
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
	if generated, prepended := MergeAgentsImport(existing); generated != nil {
		if err == nil {
			ending := string(existing[len(bytes.TrimRight(existing, "\r\n")):])
			state.Ending = &ending
		}
		state.Prepended = prepended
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
