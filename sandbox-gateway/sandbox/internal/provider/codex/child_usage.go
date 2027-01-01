package codex

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"backend/internal/provider"
)

// Some app-server versions do not forward child token notifications to
// the parent. The final token_usage_record stores the exact turn total,
// separate from both the last request and the inherited thread history.
// Only inspect a bounded tail of the confirmed child's own rollout.
func (s *session) childTurnUsage(path, threadID, turnID, rootTurnID string) *provider.TokenUsage {
	dir := filepath.Join(s.configHome(), "sessions")
	rel, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) || filepath.Ext(rel) != ".jsonl" ||
		threadID == "" || turnID == "" || rootTurnID == "" || threadID == s.threadID {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Stat(rel); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return nil
	}
	const maxTail = 512 << 10
	buf := make([]byte, min(stat.Size(), maxTail))
	offset := stat.Size() - int64(len(buf))
	if _, err := f.ReadAt(buf, offset); err != nil {
		return nil
	}
	if offset > 0 {
		_, buf, _ = bytes.Cut(buf, []byte{'\n'})
	}
	// A completion marker after the snapshot excludes partially flushed
	// reports. Never parse assistant text, prompts or tool output as usage.
	done := false
	for len(buf) > 0 {
		i := bytes.LastIndexByte(buf, '\n')
		line := buf[i+1:]
		buf = buf[:max(i, 0)]
		if !bytes.Contains(line, []byte(`"token_usage_record"`)) && !bytes.Contains(line, []byte(`"task_complete"`)) {
			continue
		}
		var record struct {
			Type    string
			Payload struct {
				Type   string
				Thread string `json:"thread_id"`
				Turn   string `json:"turn_id"`
				Root   string `json:"root_turn_id"`
				Usage  struct {
					Input  *int64 `json:"input_tokens"`
					Output *int64 `json:"output_tokens"`
					Read   int64  `json:"cached_input_tokens"`
					Write  int64  `json:"cache_write_input_tokens"`
				} `json:"turn_token_usage"`
			}
		}
		if json.Unmarshal(line, &record) != nil || record.Payload.Turn != turnID || record.Payload.Root != rootTurnID {
			continue
		}
		p := record.Payload
		if record.Type == "event_msg" && p.Type == "task_complete" {
			done = true
		}
		if done && record.Type == "token_usage_record" && p.Thread == threadID {
			u := p.Usage
			return usageSnapshot{Input: u.Input, Output: u.Output, CacheRead: u.Read, CacheWrite: u.Write}.counters()
		}
	}
	return nil
}
