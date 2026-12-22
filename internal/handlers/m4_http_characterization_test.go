package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type m4HTTPResponse struct {
	Status       int    `json:"status"`
	ContentType  string `json:"contentType"`
	CacheControl string `json:"cacheControl"`
	Body         any    `json:"body"`
}

type m4HTTPContract struct {
	t         *testing.T
	harness   *harness
	responses map[string]m4HTTPResponse
}

func newM4HTTPContract(t *testing.T, hn *harness) *m4HTTPContract {
	return &m4HTTPContract{t: t, harness: hn, responses: make(map[string]m4HTTPResponse)}
}

func (c *m4HTTPContract) request(name, method, path string, body any, status int) any {
	c.t.Helper()
	return c.record(name, c.harness.do(method, path, body), status)
}

func (c *m4HTTPContract) record(name string, w *httptest.ResponseRecorder, status int) any {
	c.t.Helper()
	if _, exists := c.responses[name]; exists {
		c.t.Fatalf("duplicate HTTP snapshot %q", name)
	}
	if w.Code != status {
		c.t.Fatalf("%s status %d, want %d, body %s", name, w.Code, status, w.Body)
	}
	if !json.Valid(w.Body.Bytes()) {
		c.t.Fatalf("%s did not return a single JSON value: %s", name, w.Body)
	}
	dec := json.NewDecoder(w.Body)
	dec.UseNumber()
	var body any
	if err := dec.Decode(&body); err != nil {
		c.t.Fatalf("%s decode JSON response: %v", name, err)
	}
	c.responses[name] = m4HTTPResponse{
		Status:       w.Code,
		ContentType:  w.Header().Get("Content-Type"),
		CacheControl: w.Header().Get("Cache-Control"),
		Body:         body,
	}
	return body
}

func (c *m4HTTPContract) assertGolden(name string) {
	c.t.Helper()
	got, err := json.MarshalIndent(c.responses, "", "  ")
	if err != nil {
		c.t.Fatal(err)
	}
	got = append(got, '\n')
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		c.t.Fatalf("read fixture %s: %v\nactual fixture:\n%s", name, err, got)
	}
	if !bytes.Equal(got, want) {
		c.t.Fatalf("HTTP contract differs from %s\nactual fixture:\n%s", name, got)
	}
}

func seedM4HTTPRows(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
}

func m4HTTPRequestTime(t *testing.T, body any, field string, persisted, before, after time.Time) {
	t.Helper()
	values, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("timed response = %#v, want JSON object", body)
	}
	raw, ok := values[field].(string)
	got, err := time.Parse(time.RFC3339Nano, raw)
	if !ok || err != nil || !got.Equal(persisted) || got.Before(before) || got.After(after) {
		t.Fatalf("%s = %#v, persisted %s, request [%s, %s]", field, values[field], persisted, before, after)
	}
	values[field] = "<persisted-request-time>"
}
