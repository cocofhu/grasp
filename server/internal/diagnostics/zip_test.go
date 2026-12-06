package diagnostics

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"math/rand"
	"testing"
)

func TestArchiveBudgetIncludesCentralDirectory(t *testing.T) {
	const limit = 64 << 10
	var buf bytes.Buffer
	z := NewZip(&buf, limit)
	data := make([]byte, 34<<10)
	_, _ = rand.New(rand.NewSource(1416)).Read(data)
	if err := z.Add("../escape", data, 0); err == nil {
		t.Fatal("accepted an unsafe archive name")
	}
	if err := z.Add("trace/first.bin", data, 4<<10); err != nil {
		t.Fatal(err)
	}
	if err := z.Add("trace/second.bin", data, 4<<10); !errors.Is(err, ErrArchiveBudget) {
		t.Fatalf("incompressible data accepted: %v", err)
	}
	if err := z.Add("trace/manifest.json", []byte(`{"truncated":true}`), 0); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > limit {
		t.Fatalf("ZIP size = %d", buf.Len())
	}
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || len(r.File) != 2 {
		t.Fatalf("ZIP = %+v, %v", r, err)
	}
	entry, err := r.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer entry.Close()
	got, err := io.ReadAll(entry)
	if !bytes.Equal(got, data) || err != nil {
		t.Fatalf("corrupt ZIP entry: %v", err)
	}
}
