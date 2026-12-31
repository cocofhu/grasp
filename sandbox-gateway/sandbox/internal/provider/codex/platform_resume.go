package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (s *session) ContinuedFrom() string { return s.forkedFrom }

// Codex persists dynamic tools on a thread. Neither thread/resume nor a
// normal thread/fork can override them. Leave legacy stdio threads alone,
// but replace the catalog before continuing a managed dynamic thread.
func (s *session) resumePlatformThread(ctx context.Context, params map[string]any, modern, supported bool) error {
	id := s.opts.ResumeSessionID
	var stamp []byte
	if s.opts.StateDir != "" {
		stamp, _ = os.ReadFile(filepath.Join(s.opts.StateDir, "codex-platform"))
	}
	if supported && string(stamp) == s.platformStamp(id) {
		return s.openPlatformThread(ctx, "thread/resume", params, true)
	}
	if !modern && len(stamp) == 0 {
		return s.openPlatformThread(ctx, "thread/resume", params, false)
	}
	raw, err := s.conn.Call(ctx, "thread/read", map[string]any{"threadId": id, "includeTurns": false})
	if err != nil {
		return fmt.Errorf("codex thread/read: %w", err)
	}
	var res struct{ Thread struct{ ID, Path string } }
	if json.Unmarshal(raw, &res) != nil || res.Thread.ID != id {
		return errors.New("codex: missing resume thread")
	}
	source, err := s.forkSource(res.Thread.Path, supported)
	if err != nil {
		return fmt.Errorf("codex: refresh thread tools: %w", err)
	}
	if source == "" {
		return s.openPlatformThread(ctx, "thread/resume", params, false)
	}
	defer func() { _ = os.Remove(source) }()
	params["path"] = source
	params["deferGoalContinuation"] = true
	return s.openPlatformThread(ctx, "thread/fork", params, supported)
}

// forkSource only reads the original rollout. Stream the unchanged conversation
// into a private, short-lived fork source, outside the Codex session index.
// The app-server owns all writes to its database and permanent history.
func (s *session) forkSource(path string, supported bool) (string, error) {
	root := filepath.Join(s.configHome(), "sessions")
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) || filepath.Ext(rel) != ".jsonl" {
		return "", errors.New("unexpected rollout path")
	}
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	// Only the first record is decoded, even for multi-megabyte histories.
	dec := json.NewDecoder(io.LimitReader(f, 4<<20))
	var meta map[string]json.RawMessage
	if err := dec.Decode(&meta); err != nil {
		return "", err
	}
	updated, err := s.refreshCatalog(meta, supported)
	if !updated || err != nil {
		return "", err
	}
	if _, err = f.Seek(dec.InputOffset(), io.SeekStart); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.opts.StateDir, "codex-fork-*.jsonl")
	if err != nil {
		return "", err
	}
	header, err := json.Marshal(meta)
	if err == nil {
		_, err = tmp.Write(header)
	}
	if err == nil {
		_, err = io.Copy(tmp, f)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func (s *session) refreshCatalog(meta map[string]json.RawMessage, supported bool) (bool, error) {
	var payload map[string]json.RawMessage
	var id string
	if string(meta["type"]) != `"session_meta"` || json.Unmarshal(meta["payload"], &payload) != nil || json.Unmarshal(payload["id"], &id) != nil || id != s.opts.ResumeSessionID {
		return false, errors.New("unrecognized Codex thread metadata")
	}
	var tools []struct{ Name string }
	if raw := payload["dynamic_tools"]; raw != nil {
		if err := json.Unmarshal(raw, &tools); err != nil {
			return false, err
		}
	}
	if len(tools) == 0 {
		return false, nil
	}
	for _, tool := range tools {
		if !strings.HasPrefix(tool.Name, platformPrefix) {
			return false, errors.New("unexpected dynamic tool in managed Codex thread")
		}
	}
	// A paginated rollout can only be opened at its indexed path. This copy
	// is a standalone fork input and must not claim the original index entry.
	delete(payload, "history_mode")
	delete(payload, "dynamic_tools")
	if supported {
		updated, err := json.Marshal(s.dynamicTools())
		if err != nil {
			return false, err
		}
		payload["dynamic_tools"] = updated
	}
	raw, err := json.Marshal(payload)
	meta["payload"] = raw
	return true, err
}
