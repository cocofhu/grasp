// Package zipfixture creates Agent archives for integration tests.
package zipfixture

import (
	"archive/zip"
	"bytes"
	"testing"
)

// BuildZIP writes metadata followed by the provided workspace entries.
func BuildZIP(t *testing.T, meta []byte, files map[string][]byte) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	w, err := zw.Create("agent.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(meta); err != nil {
		t.Fatal(err)
	}
	for path, body := range files {
		w, err := zw.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
