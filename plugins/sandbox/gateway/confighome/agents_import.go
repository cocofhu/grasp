package confighome

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const agentsImport = "@AGENTS.md"

// importAgents adapts clients that only load their own instructions file.
// The file names are fixed by the backend policy, never supplied by a profile.
func importAgents(name string) func(configHome) error {
	return func(h configHome) error {
		info, err := os.Stat(filepath.Join(h.dir, "AGENTS.md"))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid AGENTS.md in Agent configuration")
		}
		path := filepath.Join(h.dir, name)
		existing, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if hasAgentsImport(existing) {
			return nil
		}
		return os.WriteFile(path, withAgentsImport(existing), 0600)
	}
}

func withAgentsImport(existing []byte) []byte {
	eol := "\n"
	if bytes.Contains(existing, []byte("\r\n")) {
		eol = "\r\n"
	}
	// Keep the original bytes, including trailing whitespace and line endings.
	out := existing
	if len(out) != 0 {
		if !bytes.HasSuffix(out, []byte("\n")) {
			out = append(out, eol...)
		}
		if !bytes.HasSuffix(out, []byte(eol+eol)) {
			out = append(out, eol...)
		}
	}
	out = append(out, agentsImport+eol...)
	if len(existing) > 0 && !hasAgentsImport(out) {
		// An unclosed fence or HTML block would swallow an appended import.
		return append([]byte(agentsImport+eol+eol), existing...)
	}
	return out
}

// Only standalone lines in Markdown prose count. Looking at text nodes
// excludes fenced examples, indented code and multiline inline code spans.
func hasAgentsImport(src []byte) bool {
	if !bytes.Contains(src, []byte("AGENTS.md")) {
		return false
	}
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	for block := doc.FirstChild(); block != nil; block = block.NextSibling() {
		if block.Kind() != ast.KindParagraph {
			continue
		}
		for child := block.FirstChild(); child != nil; child = child.NextSibling() {
			node, ok := child.(*ast.Text)
			if !ok || !bytes.Contains(node.Value(src), []byte("AGENTS.md")) {
				continue
			}
			start := bytes.LastIndexByte(src[:node.Segment.Start], '\n') + 1
			line, _, _ := bytes.Cut(src[start:], []byte{'\n'})
			switch string(bytes.TrimSpace(line)) {
			case agentsImport, "@./AGENTS.md":
				return true
			}
		}
	}
	return false
}
