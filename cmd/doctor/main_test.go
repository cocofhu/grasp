package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyArtifactIsolation(t *testing.T) {
	const content = `{"artifactId":"probe","revision":1,"sizeBytes":12,"name":"probe.txt","sha256":"475a9cf7d564d4641a1aab461f890121c8403cb1d25533d69d31233d4e73b680"}`
	cleaned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/_internal/doctor/artifact-sessions":
			if r.Header.Get("Authorization") != "Bearer doctor-secret" {
				t.Error("missing doctor authorization")
			}
			w.Header().Set("X-Grasp-Doctor-Artifact", "probe")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(artifactSession{
				ID: "session", SessionA: "session-a", TokenA: "token-a",
				SessionB: "session-b", TokenB: "token-b", CleanupToken: "cleanup",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/_internal/doctor/artifact-sessions/session":
			if r.Header.Get("X-Grasp-Doctor-Cleanup") != "cleanup" {
				t.Error("missing cleanup token")
			}
			cleaned = true
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(r.URL.Path, "/mcp/sessions/"):
			if r.URL.Path == "/mcp/sessions/session-b" && r.Header.Get("Authorization") == "Bearer token-a" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var call struct {
				Params struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				} `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&call)
			if call.Params.Name != "get_artifact" || call.Params.Arguments["artifact_id"] != "probe" || call.Params.Arguments["revision"] != float64(1) {
				t.Error("unexpected diagnostic operation")
			}
			if r.URL.Path == "/mcp/sessions/session-b" {
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":4,"result":{"isError":true,"content":[{"type":"text","text":"not found"}]}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": 2,
				"result": map[string]any{"content": []map[string]string{{"type": "text", "text": content}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	if err := verifyArtifactIsolation(context.Background(), server.URL, "doctor-secret"); err != nil {
		t.Fatal(err)
	}
	if !cleaned {
		t.Fatal("artifact session was not cleaned")
	}
}

func TestCheckHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("authorization = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	if err := checkHTTP(context.Background(), server.URL, "secret"); err != nil {
		t.Fatal(err)
	}
}

func TestParseOptionsRejectsUnexpectedArguments(t *testing.T) {
	if _, err := parseOptions([]string{"doctor", "--run-demo", "extra"}); err == nil {
		t.Fatal("expected unexpected argument error")
	}
}

func TestParseOptionsRequiresDoctorTokenForDemo(t *testing.T) {
	t.Setenv("GRASP_DOCTOR_TOKEN", "")
	if _, err := parseOptions([]string{"doctor", "--run-demo"}); err == nil {
		t.Fatal("expected missing doctor token error")
	}
}

func TestDemoUsesCompiledArtifactSelection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		artifacts bool
	}{
		{"minimal", false}, {"full", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts, cleanups int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/health":
					w.WriteHeader(http.StatusOK)
				case "POST /_internal/doctor/sandboxes":
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(demoSandbox{ID: "demo"})
				case "DELETE /_internal/doctor/sandboxes/demo":
					cleanups++
					w.WriteHeader(http.StatusNoContent)
				case "POST /_internal/doctor/artifact-sessions":
					attempts++
					http.NotFound(w, r)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			var output strings.Builder
			args := []string{"doctor", "--api-url", server.URL, "--doctor-token", "fixture", "--run-demo"}
			var err error
			if tc.artifacts == artifactEnabled {
				err = run(args, &output)
			} else {
				err = runDoctor(args, &output, tc.artifacts)
			}
			if tc.artifacts {
				if attempts != 1 || err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(output.String(), "skipped") {
					t.Fatalf("missing Artifact endpoint: attempts=%d, err=%v, output=%s", attempts, err, output.String())
				}
			} else if err != nil || attempts != 0 || !strings.Contains(output.String(), "skipped (Artifact plugin not selected)") {
				t.Fatalf("minimal: attempts=%d, err=%v, output=%s", attempts, err, output.String())
			}
			if cleanups != 1 {
				t.Fatalf("cleanups = %d", cleanups)
			}
		})
	}
}
