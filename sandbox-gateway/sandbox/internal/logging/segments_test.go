package logging

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestDiagnosticSegmentsRotateAndPreserveOffsets(t *testing.T) {
	dir := t.TempDir()
	w, err := newSegmentWriter(dir, 260, 2, []string{"CLI_TOKEN=opaque-runtime-token"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(make([]byte, maxDiagnosticRow+1))
	for i := range 12 {
		row, _ := json.Marshal(segmentLine{Event: "agent.prompt_begin", OID: "op", Dropped: uint64(i + 1),
			Message: "HTTP failed with opaque-runtime-token and Cookie: sid=private-runtime-cookie"})
		if n, err := w.Write(row); err != nil || n != len(row) {
			t.Fatalf("write: %d %v", n, err)
		}
	}
	w.Close()
	w.Close()
	files, err := filepath.Glob(filepath.Join(w.stream, "*.jsonl"))
	if err != nil || len(files) != 2 {
		t.Fatalf("retention: %+v %v", files, err)
	}
	sort.Strings(files)
	wantOffset := int64(0)
	for i, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		header, data, ok := strings.Cut(string(body), "\n")
		var record struct {
			Offset int64 `json:"stream_offset"`
		}
		if !ok || json.Unmarshal([]byte(header), &record) != nil || record.Offset <= 0 || (i > 0 && record.Offset != wantOffset) {
			t.Fatalf("stream cursor: %s (want %d after rotation)", header, wantOffset)
		}
		wantOffset = record.Offset + int64(len(data))
		if strings.Contains(data, "opaque-runtime-token") || strings.Contains(data, "private-runtime-cookie") || !strings.Contains(data, `"oid":"op"`) {
			t.Fatalf("scrubbed record lost metadata or retained a secret: %s", data)
		}
	}
	other, err := newSegmentWriter(dir, 260, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	if other.stream == w.stream {
		t.Fatal("a process restart reused the stream cursor")
	}
}
