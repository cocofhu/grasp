package cursorsdk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"backend/internal/provider"
)

func TestLocalSummaryProtocol(t *testing.T) {
	bin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires node")
	}
	dir := t.TempDir()
	sdk := filepath.Join(dir, "node_modules", "@cursor", "sdk")
	if err := os.MkdirAll(sdk, 0o700); err != nil {
		t.Fatal(err)
	}
	const fake = `
    let n=0;
    exports.Agent={create:async opts=>{
      if (!opts.local) throw new Error("expected local agent")
      return {agentId:"saved",summarize:async()=>{
        const i=n++
        return {id:"r",wait:async()=>({status:i===3?"error":"finished"}),
          async *stream() {
            yield {type:"summary",run_id:"other",agent_id:"saved",status:"completed"}
            if(i!==1) yield {type:"summary",run_id:"r",agent_id:"saved",status:i===2?"error":"completed",fallback:true}
          }
        }
      }}
    }}`
	if err := os.WriteFile(filepath.Join(sdk, "index.js"), []byte(fake), 0o600); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("bridge.mjs")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	proc, err := startProcess(ctx, bin, dir, []string{"GRASP_CURSOR_SDK_DIR=" + dir}, []string{script})
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(provider.OpenOptions{Cwd: dir}, nil, nil, proc, selection{})
	defer func() { _ = s.Close() }()
	proc.serve(s.onEvent)
	if err := s.open(ctx, "test", nil); err != nil {
		t.Fatal(err)
	}
	for i, want := range []provider.CompactState{provider.CompactCompleted, provider.CompactUnknown, provider.CompactFailed, provider.CompactFailed} {
		if got := s.Compact(ctx); got.State != want || got.Trimmed != (i == 0) {
			t.Fatalf("case %d: %+v", i, got)
		}
	}
}
