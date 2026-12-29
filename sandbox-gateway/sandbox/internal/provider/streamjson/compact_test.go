package streamjson

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"backend/internal/provider"
)

func TestCompactBoundaryAndSameSession(t *testing.T) {
	for _, tool := range []provider.Name{provider.ClaudeCode, provider.CodeBuddy} {
		for _, tc := range []struct {
			id   string
			want provider.CompactState
		}{
			{"saved", provider.CompactCompleted}, {"none", provider.CompactUnknown}, {"empty", provider.CompactSkipped},
			{"auto", provider.CompactUnknown}, {"rejected", provider.CompactFailed},
		} {
			t.Run(string(tool)+"/"+tc.id, func(t *testing.T) {
				dir := t.TempDir()
				bin := filepath.Join(dir, "tool")
				const script = `#!/bin/sh
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--resume" ]; then saved="$2"; fi
  shift
done
read -r envelope
printf '%s\n' "$envelope" >> input
[ -n "$saved" ] || exit 1
if [ "$saved" = rejected ]; then exit 1; fi
printf '{"type":"ai-title","session_id":"other","aiTitle":"Other thread"}\n'
printf '{"type":"ai-title","session_id":"%s","aiTitle":"Early title"}\n' "$saved"
if [ "$saved" != none ]; then
  n=130; trigger=manual
  if [ "$saved" = empty ]; then n=0; fi
  if [ "$saved" = auto ]; then trigger=auto; fi
  printf '{"type":"system","subtype":"compact_boundary","session_id":"%s","compact_metadata":{"trigger":"%s","pre_tokens":%s,"post_tokens":34}}\n' "$saved" "$trigger" "$n"
fi
printf '{"type":"ai-title","session_id":"%s","aiTitle":"Late title"}\n' "$saved"
printf '{"type":"result","subtype":"success","num_turns":1,"session_id":"%s","result":"internal"}\n' "$saved"
`
				if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
				var frames int
				s, err := New(Config{AgentName: tool, Bin: bin, PromptMode: PromptStdinJSON, ResumeFlag: "--resume"}).
					Open(t.Context(), t.Context(), provider.OpenOptions{Cwd: dir, ResumeSessionID: tc.id}, func(json.RawMessage) { frames++ }, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				got := s.(provider.Compactor).Compact(t.Context())
				if got.State != tc.want || s.SessionID() != tc.id || frames != 0 {
					t.Fatalf("result=%+v session=%s frames=%d", got, s.SessionID(), frames)
				}
				if got.State == provider.CompactCompleted && (*got.BeforeTokens != 130 || *got.AfterTokens != 34) {
					t.Fatalf("wrong context sizes: %+v", got)
				}
				raw, err := os.ReadFile(filepath.Join(dir, "input"))
				var input struct {
					Message struct{ Content []struct{ Text string } }
				}
				if err != nil || json.Unmarshal(raw, &input) != nil || len(input.Message.Content) != 1 || input.Message.Content[0].Text != "/compact" {
					t.Fatalf("input = %s, %v", raw, err)
				}
			})
		}
	}
}
