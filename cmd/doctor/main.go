package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const doctorSubcommand = "doctor"

type options struct {
	apiURL      string
	doctorToken string
	timeout     time.Duration
	runDemo     bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "doctor failed: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	return runDoctor(args, out, artifactEnabled)
}

func runDoctor(args []string, out io.Writer, checkArtifacts bool) error {
	if len(args) > 0 && args[0] == doctorSubcommand {
		args = args[1:]
	}
	opts, err := parseOptions(args)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), opts.timeout)
	defer cancel()

	if err := checkHTTP(ctx, opts.apiURL+"/api/health", ""); err != nil {
		return fmt.Errorf("service API: %w", err)
	}
	_, _ = fmt.Fprintln(out, "Service API .............. healthy")
	if !opts.runDemo {
		return nil
	}

	created, err := createDemoSandbox(ctx, opts.apiURL, opts.doctorToken)
	if err != nil {
		return fmt.Errorf("create demo sandbox: %w", err)
	}
	cleanup := func() error {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		return deleteDemoSandbox(cleanupCtx, opts.apiURL, opts.doctorToken, created.ID)
	}
	cleaned := false
	defer func() {
		if !cleaned {
			_ = cleanup()
		}
	}()

	_, _ = fmt.Fprintln(out, "Demo sandbox ............. passed")

	if checkArtifacts {
		if err := verifyArtifactIsolation(ctx, opts.apiURL, opts.doctorToken); err != nil {
			return fmt.Errorf("artifact isolation: %w", err)
		}
		_, _ = fmt.Fprintln(out, "Artifact isolation ....... verified")
	} else {
		_, _ = fmt.Fprintln(out, "Artifact isolation ....... skipped (Artifact plugin not selected)")
	}

	if err := cleanup(); err != nil {
		return fmt.Errorf("delete demo sandbox: %w", err)
	}
	cleaned = true
	_, _ = fmt.Fprintln(out, "Cleanup .................. passed")
	return nil
}

func parseOptions(args []string) (options, error) {
	port := os.Getenv("GRASP_PORT")
	if port == "" {
		port = "8080"
	}
	var opts options
	fs := flag.NewFlagSet("grasp doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.apiURL, "api-url", "http://127.0.0.1:"+port, "Grasp base URL")
	fs.StringVar(&opts.doctorToken, "doctor-token", os.Getenv("GRASP_DOCTOR_TOKEN"), "local doctor control-plane token")
	fs.DurationVar(&opts.timeout, "timeout", 3*time.Minute, "overall timeout")
	fs.BoolVar(&opts.runDemo, "run-demo", false, "create a sandbox and verify artifact isolation when enabled")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if fs.NArg() != 0 {
		return options{}, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if opts.timeout <= 0 {
		return options{}, errors.New("timeout must be positive")
	}
	opts.apiURL = strings.TrimRight(strings.TrimSpace(opts.apiURL), "/")
	if opts.apiURL == "" {
		return options{}, errors.New("api-url must not be empty")
	}
	if opts.runDemo && strings.TrimSpace(opts.doctorToken) == "" {
		return options{}, errors.New("GRASP_DOCTOR_TOKEN or --doctor-token is required with --run-demo")
	}
	return opts, nil
}

func checkHTTP(ctx context.Context, url, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s returned %s", url, resp.Status)
	}
	return nil
}

type artifactSession struct {
	ID           string `json:"id"`
	ProbeID      string `json:"-"`
	SessionA     string `json:"session_a"`
	TokenA       string `json:"token_a"`
	SessionB     string `json:"session_b"`
	TokenB       string `json:"token_b"`
	CleanupToken string `json:"cleanup_token"`
}

type demoSandbox struct {
	ID string `json:"id"`
}

func createDemoSandbox(ctx context.Context, apiURL, doctorToken string) (demoSandbox, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/_internal/doctor/sandboxes", nil)
	if err != nil {
		return demoSandbox{}, err
	}
	req.Header.Set("Authorization", "Bearer "+doctorToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return demoSandbox{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return demoSandbox{}, fmt.Errorf("create sandbox returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var sandbox demoSandbox
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&sandbox); err != nil {
		return demoSandbox{}, err
	}
	if strings.TrimSpace(sandbox.ID) == "" {
		return demoSandbox{}, errors.New("create sandbox returned an empty id")
	}
	return sandbox, nil
}

func deleteDemoSandbox(ctx context.Context, apiURL, doctorToken, id string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, apiURL+"/_internal/doctor/sandboxes/"+id, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+doctorToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return fmt.Errorf("delete sandbox returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

type rpcResponse struct {
	Result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
}

func verifyArtifactIsolation(ctx context.Context, apiURL, doctorToken string) error {
	session, err := startArtifactSession(ctx, apiURL, doctorToken)
	if err != nil {
		return err
	}
	cleaned := false
	defer func() {
		if !cleaned {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = cleanupArtifactSession(cleanupCtx, apiURL, doctorToken, session)
		}
	}()

	args := map[string]any{"artifact_id": session.ProbeID, "revision": 1}
	var got struct {
		ArtifactID, Name, SHA256 string
		Revision, SizeBytes      int
	}
	const content = "grasp-doctor"
	read, status, err := callMCP(ctx, apiURL, session.SessionA, session.TokenA, 2, "get_artifact", args)
	if err != nil || status != http.StatusOK || read.Result.IsError || len(read.Result.Content) != 1 ||
		json.Unmarshal([]byte(read.Result.Content[0].Text), &got) != nil ||
		got.ArtifactID != session.ProbeID || got.Revision != 1 || got.Name != "probe.txt" ||
		got.SizeBytes != len(content) || got.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) {
		return errors.New("same-session read failed")
	}
	_, status, err = callMCP(ctx, apiURL, session.SessionB, session.TokenA, 3, "get_artifact", args)
	if err != nil || status != http.StatusUnauthorized {
		return errors.New("cross-session token was not rejected")
	}
	read, status, err = callMCP(ctx, apiURL, session.SessionB, session.TokenB, 4, "get_artifact", args)
	if err != nil || status != http.StatusOK || !read.Result.IsError {
		return errors.New("artifact was visible in another session")
	}
	if err := cleanupArtifactSession(ctx, apiURL, doctorToken, session); err != nil {
		return err
	}
	cleaned = true
	return nil
}

func startArtifactSession(ctx context.Context, apiURL, doctorToken string) (artifactSession, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/_internal/doctor/artifact-sessions", nil)
	if err != nil {
		return artifactSession{}, err
	}
	req.Header.Set("Authorization", "Bearer "+doctorToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return artifactSession{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var session artifactSession
	if resp.StatusCode != http.StatusCreated {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return artifactSession{}, fmt.Errorf("start artifact session returned %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&session); err != nil {
		return artifactSession{}, err
	}
	session.ProbeID = resp.Header.Get("X-Grasp-Doctor-Artifact")
	if session.ID == "" || session.ProbeID == "" || session.SessionA == "" || session.TokenA == "" || session.SessionB == "" || session.TokenB == "" || session.CleanupToken == "" {
		return artifactSession{}, errors.New("start artifact session returned incomplete credentials")
	}
	return session, nil
}

func cleanupArtifactSession(ctx context.Context, apiURL, doctorToken string, session artifactSession) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, apiURL+"/_internal/doctor/artifact-sessions/"+session.ID, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+doctorToken)
	req.Header.Set("X-Grasp-Doctor-Cleanup", session.CleanupToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("cleanup artifact session returned %s", resp.Status)
	}
	return nil
}

func callMCP(ctx context.Context, apiURL, sessionID, token string, id int, tool string, arguments map[string]any) (rpcResponse, int, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": arguments,
		},
	})
	if err != nil {
		return rpcResponse{}, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/mcp/sessions/"+sessionID, bytes.NewReader(body))
	if err != nil {
		return rpcResponse{}, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return rpcResponse{}, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return rpcResponse{}, resp.StatusCode, nil
	}
	var out rpcResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return rpcResponse{}, resp.StatusCode, err
	}
	return out, resp.StatusCode, nil
}
