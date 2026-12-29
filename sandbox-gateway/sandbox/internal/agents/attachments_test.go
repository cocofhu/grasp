package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"backend/internal/provider"
)

// Capture the actual subprocess input for each registered one-shot transport.
const attachmentCLI = `#!/bin/sh
set -eu
printf '%s\0' "$@" > args
case "$0" in
  */claude|*/codebuddy)
    IFS= read -r line
    printf '%s\n' "$line" > message
    echo '{"type":"user","isReplay":true,"message":{"content":[{"type":"text","text":"received"}]}}'
    echo '{"type":"result","subtype":"success","session_id":"session","result":"ok"}' ;;
  */gemini)
    echo '{"type":"init","session_id":"session"}'
    echo '{"type":"result","status":"success"}' ;;
  */deveco)
    echo '{"type":"step_finish","sessionID":"session","part":{"reason":"stop"}}' ;;
esac
`

func TestOneShotAttachmentDelivery(t *testing.T) {
	for _, tc := range []struct {
		name        provider.Name
		bin, resume string
	}{
		{provider.ClaudeCode, "claude", "--resume"},
		{provider.CodeBuddy, "codebuddy", "--resume"},
		{provider.Gemini, "gemini", "-r"},
		{provider.DevEco, "deveco", "--session"},
	} {
		t.Run(string(tc.name), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("TMPDIR", dir)
			t.Setenv("CONFIG_ROOT", dir)
			t.Setenv("GRASP_MODEL_CONNECTION", "")
			if err := os.WriteFile(filepath.Join(dir, tc.bin), []byte(attachmentCLI), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			files := []provider.PromptImage{
				{Ref: "blob:pic", Name: "shot.png", MimeType: "image/png", Data: "cGl4ZWxz"},
				{Ref: "blob:note", Name: "old note.txt", MimeType: "text/plain", Data: "aGVsbG8=", History: true},
			}
			picture := filepath.Join(dir, "sbx-attach", "pic", "shot.png")
			note := filepath.Join(dir, "sbx-attach", "note", "old note.txt")
			opts := provider.OpenOptions{Cwd: dir, Model: "model-a"}
			text := "read\nthese"
			for turn := range 2 {
				sess, err := Get(tc.name).Open(ctx, ctx, opts, func(json.RawMessage) {}, nil)
				if err != nil {
					t.Fatal(err)
				}
				res, err := sess.Prompt(ctx, text, files)
				opts.ResumeSessionID = sess.SessionID()
				if closeErr := sess.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
				if err != nil || res.StopReason != "end_turn" || opts.ResumeSessionID != "session" {
					t.Fatalf("turn %d: %+v, %v, session %q", turn, res, err, opts.ResumeSessionID)
				}
				args, err := os.ReadFile(filepath.Join(dir, "args"))
				if err != nil {
					t.Fatal(err)
				}
				argv := strings.Split(strings.TrimSuffix(string(args), "\x00"), "\x00")
				if !slices.Contains(argv, opts.Model) || (turn == 1 && !slices.Contains(argv, tc.resume)) {
					t.Fatalf("missing model or resume flag: %q", argv)
				}
				var prompt string
				switch tc.name {
				case provider.Gemini:
					if argv[0] != "-p" || len(argv) < 2 {
						t.Fatalf("missing print value: %q", argv)
					}
					prompt = argv[1]
				case provider.DevEco:
					if i := slices.Index(argv, "--dir"); i < 0 || i+1 >= len(argv) || argv[i+1] != dir {
						t.Fatalf("workspace argument: %q", argv)
					}
					prompt = argv[len(argv)-1]
				default:
					if !slices.Contains(argv, "--replay-user-messages") || !slices.Contains(argv, "--input-format") || bytes.Contains(args, []byte(picture)) {
						t.Fatalf("expected acknowledged stdin input: %q", argv)
					}
					prompt = readUserInput(t, dir)
				}
				if !strings.HasPrefix(prompt, text) || strings.Contains(prompt, "cGl4ZWxz") || strings.Contains(prompt, "aGVsbG8=") {
					t.Fatalf("unexpected prompt %q", prompt)
				}
				for path, want := range map[string]string{picture: "pixels", note: "hello"} {
					data, err := os.ReadFile(path)
					if strings.Count(prompt, path) != 1 || err != nil || string(data) != want {
						t.Fatalf("turn %d cannot reopen %s from prompt %q: %q %v", turn, path, prompt, data, err)
					}
				}
				opts.Model, text, files = "model-b", "reopen "+picture+" and "+note, nil
			}
		})
	}
}

func readUserInput(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "message"))
	if err != nil {
		t.Fatal(err)
	}
	var event struct {
		Type    string
		Message struct {
			Role    string
			Content []struct{ Type, Text string }
		}
	}
	if err := json.Unmarshal(data, &event); err != nil || event.Type != "user" || event.Message.Role != "user" ||
		len(event.Message.Content) != 1 || event.Message.Content[0].Type != "text" {
		t.Fatalf("expected one text block, got %s (%v)", data, err)
	}
	return event.Message.Content[0].Text
}
