package router

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type httpResponseSnapshot struct {
	Name    string            `json:"name"`
	Method  string            `json:"method"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    any               `json:"body"`
}

type httpContractSnapshot struct {
	t        *testing.T
	expected []httpResponseSnapshot
	actual   []httpResponseSnapshot
}

func newHTTPContractSnapshot(t *testing.T, filename string) *httpContractSnapshot {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", filename))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := &httpContractSnapshot{t: t}
	if err := json.Unmarshal(data, &snapshot.expected); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func (s *httpContractSnapshot) record(server *httptest.Server, name, method, path string, cookie *http.Cookie, headers map[string]string, wantStatus int) (http.Header, []byte) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, server.URL+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		s.t.Fatalf("%s: %v", name, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if resp.StatusCode != wantStatus {
		s.t.Fatalf("%s %s: %d %s, want %d", method, name, resp.StatusCode, body, wantStatus)
	}
	if method == http.MethodHead && len(body) != 0 {
		s.t.Fatalf("%s sent a HEAD body %q", name, body)
	}
	capture := httpResponseSnapshot{
		Name: name, Method: method, Status: resp.StatusCode, Body: string(body),
		Headers: make(map[string]string),
	}
	for _, name := range []string{
		"Accept-Ranges", "Content-Disposition", "Content-Length", "Content-Range", "Content-Security-Policy",
		"Content-Type", "ETag", "Last-Modified", "X-Content-Type-Options", "X-Frame-Options",
	} {
		if value := resp.Header.Get(name); value != "" {
			capture.Headers[name] = value
		}
	}
	media, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch media {
	case "application/json":
		if len(body) != 0 {
			if err := json.Unmarshal(body, &capture.Body); err != nil {
				s.t.Fatalf("%s decode JSON: %v", name, err)
			}
		}
	case "multipart/byteranges":
		capture.Headers["Content-Type"] = media + "; boundary=<dynamic>"
		if method != http.MethodHead {
			capture.Body = snapshotByteRanges(s.t, string(body), params["boundary"])
		}
	}
	s.actual = append(s.actual, capture)
	return resp.Header, body
}

func snapshotByteRanges(t *testing.T, body, boundary string) []any {
	t.Helper()
	reader := multipart.NewReader(strings.NewReader(body), boundary)
	var captured []any
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return captured
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		captured = append(captured, map[string]any{
			"Content-Type":  part.Header.Get("Content-Type"),
			"Content-Range": part.Header.Get("Content-Range"),
			"body":          string(data),
		})
	}
}

func (s *httpContractSnapshot) assert() {
	s.t.Helper()
	if len(s.actual) != len(s.expected) {
		s.t.Fatalf("captured %d responses, want %d", len(s.actual), len(s.expected))
	}
	for i, got := range s.actual {
		want := s.expected[i]
		if !reflect.DeepEqual(got, want) {
			s.t.Errorf("%s %s\ngot:  %+v\nwant: %+v", got.Method, got.Name, got, want)
		}
	}
}
