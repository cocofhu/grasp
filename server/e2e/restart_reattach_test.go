//go:build e2ereal

// Package e2e holds end-to-end tests that drive a real Grasp stack (gateway +
// control plane + sandbox containers) through Docker Compose and OpenCode.
// CI runs the local model fixture. Set DEEPSEEK_API_KEY for a live model run.
//
// Build both images from the same checkout so the sandbox IMAGE_LEVEL satisfies
// the runtime bundle shipped in the control plane image.
//
//	docker build -t universal-sandbox:e2e-restart sandbox-gateway/sandbox
//	docker build -t sandbox-gateway:e2e sandbox-gateway
//	docker build -f server/Dockerfile -t grasp:e2e .
//	cd server
//	DEEPSEEK_API_KEY=... SANDBOX_GATEWAY_IMAGE=sandbox-gateway:e2e SANDBOX_IMAGE=universal-sandbox:e2e-restart go test -tags e2ereal ./e2e -run TestRestartReattach -v -timeout 30m
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	e2eProject   = "grasp-e2e"
	e2ePort      = "18080"
	e2eGateway   = "18899"
	sleepSeconds = 97
	e2ePassword  = "fixture-restart-test-password"
)

type stack struct {
	t        *testing.T
	root     string
	api      string
	env      []string
	artifact string
	client   *http.Client
	purpose  string
}

func TestRestartReattach(t *testing.T) {
	fixtureURL := os.Getenv("GRASP_RESTART_MODEL_URL")
	apiKey := os.Getenv("DEEPSEEK_API_KEY")
	if fixtureURL == "" && apiKey == "" {
		t.Skip("set GRASP_RESTART_MODEL_URL or DEEPSEEK_API_KEY")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	t.Run("session_opt_in", func(t *testing.T) {
		testRestartReattach(t, fixtureURL, apiKey, false)
	})
	t.Run("legacy_opt_out", func(t *testing.T) {
		testRestartReattach(t, fixtureURL, apiKey, true)
	})
}

func testRestartReattach(t *testing.T, fixtureURL, apiKey string, legacy bool) {
	t.Helper()
	s := newStack(t)
	s.artifact = filepath.Join(s.artifact, strings.ReplaceAll(t.Name(), "/", "-"))
	if err := os.MkdirAll(s.artifact, 0o755); err != nil {
		t.Fatal(err)
	}
	s.purpose = "solo"
	s.env = append(s.env, "GRASP_SESSION_RUNS=true")
	if legacy {
		s.purpose = "run"
		s.env = append(s.env, "GRASP_SESSION_RUNS=false")
	}
	s.up()

	marker := "E2E-" + randHex(6)
	var model restartModel
	if fixtureURL != "" {
		model = s.configureRestartFixture(fixtureURL, marker, marker+"-B")
	} else {
		model = restartModel{apiKey: apiKey, provider: "deepseek", baseURL: "https://api.deepseek.com/v1", id: s.pickModel()}
	}
	t.Logf("using %s model %s", model.provider, model.id)
	s.onboard(model)
	wfID := s.createWorkflow(fixtureURL != "")
	// A single resident keeps the second run queued across the restart.
	settings := map[string]any{"max_sandboxes": 1}
	if !legacy {
		// Capacity is independent of the Agent's transport retry budget.
		settings["node_auto_retry_max"] = 0
	}
	s.mustDo(http.MethodPut, "/api/settings", settings, nil)

	runA := s.startRun(wfID, marker)
	runB := s.startRun(wfID, marker+"-B")

	sbName := s.waitSandboxRunning(runA, 6*time.Minute)
	t.Logf("run A sandbox %s", sbName)
	// Anchored: the opencode command line carries the whole prompt, which
	// mentions the same command.
	sleepProc := fmt.Sprintf("^sleep %d$", sleepSeconds)
	s.waitProcess(sbName, sleepProc, 6*time.Minute)
	if st := s.runStatus(runB); st != "queued" {
		t.Fatalf("run B status = %q before restart, want queued", st)
	}

	// The control plane must exit promptly instead of draining the agent run.
	start := time.Now()
	s.compose("stop", "-t", "120", "grasp")
	if d := time.Since(start); d > 8*time.Second {
		t.Fatalf("control plane took %s to stop, want a fast exit", d)
	} else {
		t.Logf("control plane stopped in %s", d.Round(time.Millisecond))
	}
	if !s.processRunning(sbName, sleepProc) {
		t.Fatal("agent tool call died with the control plane")
	}
	s.compose("up", "-d", "--wait", "grasp")
	s.login()

	if st := s.runStatus(runA); st != "running" {
		t.Fatalf("run A status = %q after restart, want running", st)
	}
	if st := s.runStatus(runB); st != "queued" {
		t.Fatalf("run B status = %q after restart, want queued", st)
	}

	a := s.waitRunDone(runA, 10*time.Minute)
	if a.Status != "completed" {
		t.Fatalf("run A finished %q, want completed", a.Status)
	}
	if legacy && !a.hasTrace("work", "reattach", sbName) {
		t.Errorf("run A trace has no reattach of %s: %s", sbName, a.traceSummary())
	}
	if n := len(a.NodeExecutions["work"]); n != 1 {
		t.Errorf("work node ran %d times, want one continued visit", n)
	}
	if got := s.runSandboxes(runA); len(got) != 1 || got[0] != sbName {
		t.Errorf("run A sandboxes = %v, want only %s", got, sbName)
	}
	if !strings.Contains(string(a.NodeRuns["work"]), marker) {
		t.Errorf("work node output does not mention marker %s", marker)
	}
	out, err := exec.Command("docker", "exec", container(sbName), "cat", "/tmp/e2e-marker.txt").Output()
	if err != nil || strings.TrimSpace(string(out)) != marker {
		t.Fatalf("original side effect should occur once, got %q (%v)", out, err)
	}

	// A has released its execution slot, but its resident still counts against
	// the sandbox limit. Wait for B to reach that limit before allowing it in.
	if !legacy {
		s.waitForCapacityQueue(runB)
	}
	s.mustDo(http.MethodPut, "/api/settings", map[string]any{"max_sandboxes": 2}, nil)
	secondSandbox := s.waitSandboxRunning(runB, 6*time.Minute)
	b := s.run(runB)
	if b.Status != "running" {
		t.Fatalf("run B status = %q after A finished, want running", b.Status)
	}
	if !legacy {
		if got := s.runSandboxes(runB); len(got) != 1 || got[0] != secondSandbox || secondSandbox == sbName {
			t.Fatalf("run B sandboxes = %v, want only %s for B", got, secondSandbox)
		}
		if n := len(b.NodeExecutions["work"]); n != 1 {
			t.Fatalf("run B entered the work node %d times, want one", n)
		}
	}
	s.mustDo(http.MethodPost, "/api/runs/"+runB+"/cancel", nil, nil)
}

func newStack(t *testing.T) *stack {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	image := os.Getenv("GRASP_IMAGE")
	if image == "" {
		image = "grasp:e2e"
	}
	artifact := filepath.Join(root, "e2e-artifacts")
	_ = os.MkdirAll(artifact, 0o755)
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	s := &stack{
		t: t, root: root, api: "http://127.0.0.1:" + e2ePort, artifact: artifact,
		env: append(os.Environ(),
			"COMPOSE_PROJECT_NAME="+e2eProject,
			"GRASP_IMAGE="+image,
			"GRASP_PORT="+e2ePort,
			"GRASP_GATEWAY_PORT="+e2eGateway,
			"GRASP_SECRETS_KEY="+base64.StdEncoding.EncodeToString(secret),
			"GRASP_DOCTOR_TOKEN="+randHex(32),
		),
	}
	jar, _ := cookiejar.New(nil)
	s.client = &http.Client{Jar: jar}
	t.Cleanup(s.down)
	return s
}

func (s *stack) compose(args ...string) string {
	s.t.Helper()
	full := append([]string{"compose", "-f", "compose.release.yaml", "-f", "server/e2e/compose.e2e.yaml"}, args...)
	cmd := exec.Command("docker", full...)
	cmd.Dir = s.root
	cmd.Env = s.env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		s.t.Fatalf("docker compose %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

func (s *stack) up() {
	s.t.Helper()
	s.compose("up", "-d", "--wait")
	code := strings.TrimSpace(s.compose("exec", "-T", "grasp", "/app/grasp-server", "setup-code"))
	if decoded, err := hex.DecodeString(code); err != nil || len(decoded) != 32 {
		s.t.Fatal("setup-code did not return a valid installation code on stdout")
	}
	s.mustDo(http.MethodPost, "/api/auth/setup", map[string]any{
		"username": "admin", "password": e2ePassword, "setup_code": code,
	}, nil)
}

func (s *stack) login() {
	s.t.Helper()
	s.mustDo(http.MethodPost, "/api/auth/login", map[string]any{"username": "admin", "password": e2ePassword}, nil)
}

func (s *stack) down() {
	cmd := exec.Command("docker", "compose", "-f", "compose.release.yaml", "-f", "server/e2e/compose.e2e.yaml", "logs", "--no-color", "--timestamps")
	cmd.Dir, cmd.Env = s.root, s.env
	if out, err := cmd.CombinedOutput(); err == nil {
		_ = os.WriteFile(filepath.Join(s.artifact, "compose.log"), out, 0o644)
	}
	// The gateway knows every sandbox it created, including ones the control
	// plane already let go of.
	for _, id := range gatewaySandboxes() {
		c := container(id)
		if c != "" {
			if out, err := exec.Command("docker", "logs", "--timestamps", c).CombinedOutput(); err == nil {
				_ = os.WriteFile(filepath.Join(s.artifact, "sandbox-"+id+".log"), out, 0o644)
			}
		}
		gatewayDelete(id)
		if c != "" {
			_ = exec.Command("docker", "rm", "-f", c).Run()
		}
	}
	cmd = exec.Command("docker", "compose", "-f", "compose.release.yaml", "-f", "server/e2e/compose.e2e.yaml", "down", "--volumes", "--remove-orphans", "-t", "5")
	cmd.Dir, cmd.Env = s.root, s.env
	_ = cmd.Run()
}

const gatewayAPI = "http://127.0.0.1:" + e2eGateway + "/api/v1/sandboxes"

func gatewayRequest(method, url string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer grasp-local-demo")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return resp, nil
}

func gatewaySandboxes() []string {
	resp, err := gatewayRequest(http.MethodGet, gatewayAPI)
	if err != nil {
		return nil
	}
	var out struct {
		Sandboxes []struct {
			ID string `json:"id"`
		} `json:"sandboxes"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil
	}
	ids := make([]string, 0, len(out.Sandboxes))
	for _, sb := range out.Sandboxes {
		ids = append(ids, sb.ID)
	}
	return ids
}

func gatewayDelete(id string) {
	_, _ = gatewayRequest(http.MethodDelete, gatewayAPI+"/"+id)
}

func (s *stack) do(method, path string, body, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, s.api+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return resp.StatusCode, json.Unmarshal(raw, out)
	}
	return resp.StatusCode, nil
}

func (s *stack) getJSON(path string, out any) error {
	_, err := s.do(http.MethodGet, path, nil, out)
	return err
}

func (s *stack) mustDo(method, path string, body, out any) {
	s.t.Helper()
	if _, err := s.do(method, path, body, out); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stack) pickModel() string {
	var res struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	s.mustDo(http.MethodGet, "/api/opencode/providers/deepseek/models", nil, &res)
	// Ids the sandbox's opencode build knows; newer catalog ids can make
	// `opencode run` exit at once.
	for _, want := range []string{"deepseek-flash", "deepseek-chat"} {
		for _, m := range res.Models {
			if m.ID == want {
				return m.ID
			}
		}
	}
	if len(res.Models) > 0 {
		return res.Models[0].ID
	}
	return "deepseek-chat"
}

type restartModel struct {
	apiKey, provider, baseURL, id string
}

// configureRestartFixture tells the local endpoint which real OpenCode tool
// calls must execute before the first run can finish.
func (s *stack) configureRestartFixture(endpoint string, markers ...string) restartModel {
	s.t.Helper()
	// onboard runs the wizard in English, so the Agents get English tool results.
	implementationWritten := prompts.Text(lang.EN, prompts.McpImplementationResultOk, nil)
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme != "http" || base.Hostname() != "127.0.0.1" || base.Port() == "" {
		s.t.Fatal("restart model fixture must listen on an explicit loopback port")
	}
	scenarios := make([]map[string]any, 0, len(markers))
	for _, marker := range markers {
		command := fmt.Sprintf("sleep %d && echo %s >> /tmp/e2e-marker.txt && cat /tmp/e2e-marker.txt", sleepSeconds, marker)
		scenarios = append(scenarios, map[string]any{
			"id": marker,
			"turns": []map[string]any{{
				"id": "restart", "reply": marker,
				"actions": []map[string]any{
					{"kind": "shell", "command": command, "expect": []string{marker}},
					{"kind": "tool", "name": "grasp-tool_set_implementation_result", "expect": []string{implementationWritten},
						"arguments": map[string]string{"summary": marker}},
					{"kind": "tool", "name": "grasp-tool_node_complete", "expect": []string{marker},
						"arguments": map[string]string{"status": "success", "summary": marker, "handoff": marker}},
				},
			}},
		})
	}
	payload, err := json.Marshal(scenarios)
	if err != nil {
		s.t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(strings.TrimRight(endpoint, "/")+"/__mock/scenarios", "application/json", bytes.NewReader(payload))
	if err != nil {
		s.t.Fatalf("register restart model scenarios: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		s.t.Fatalf("register restart model scenarios: HTTP %d", resp.StatusCode)
	}
	return restartModel{
		apiKey: "local-restart-fixture", provider: "openai", id: "gpt-5",
		baseURL: "http://host.docker.internal:" + base.Port() + "/v1",
	}
}

func (s *stack) onboard(model restartModel) {
	s.t.Helper()
	var credential, connection, configuration struct {
		ID string `json:"id"`
	}
	// Create the same reference chain as the credentials/model configuration UI.
	// Only the credential request carries the API key; failures must not print it.
	if code, err := s.do(http.MethodPost, "/api/workspace/credentials", map[string]any{
		"purpose": "model_api", "issuer": model.provider, "name": "E2E model key", "value": model.apiKey,
	}, &credential); err != nil {
		s.t.Fatalf("create model credential failed with status %d", code)
	}
	if credential.ID == "" {
		s.t.Fatal("created model credential has no id")
	}
	s.mustDo(http.MethodPost, "/api/workspace/model-connections", map[string]any{
		"name": "E2E model service", "providerId": model.provider,
		"protocol": "openai-chat-completions", "baseUrl": model.baseURL,
		"credentialId": credential.ID, "auth": map[string]any{"scheme": "bearer"},
		"models": []map[string]any{{"id": model.id, "source": "manual", "capabilities": map[string]bool{"toolCalls": true}}},
	}, &connection)
	if connection.ID == "" {
		s.t.Fatal("created model connection has no id")
	}
	s.mustDo(http.MethodPost, "/api/workspace/model-configurations", map[string]any{
		"name": "E2E OpenCode model", "backend": "opencode",
		"binding": map[string]any{"kind": "connection", "connectionId": connection.ID, "modelId": model.id},
	}, &configuration)
	if configuration.ID == "" {
		s.t.Fatal("created model configuration has no id")
	}
	body := map[string]any{
		"modelConfigurationId": configuration.ID,
		"language":             "en",
		"agents": []map[string]any{
			{"templateId": "clarify", "name": "Clarify"},
			{"templateId": "implement", "name": "Implement"},
			{"templateId": "test_review", "name": "TestReview"},
			{"templateId": "deliver", "name": "Deliver"},
		},
	}
	s.mustDo(http.MethodPost, "/api/workspace/bootstrap-onboarding", body, nil)
	// The implement template parks for human review after its run; this test
	// needs the node to finish on its own.
	var agent map[string]any
	s.mustDo(http.MethodGet, "/api/agents/Implement", nil, &agent)
	binding, _ := agent["modelBinding"].(map[string]any)
	if agent["acpBackend"] != "opencode" || binding["kind"] != "configuration" || binding["configurationId"] != configuration.ID {
		s.t.Fatal("onboarding did not bind the Agent to the selected OpenCode model configuration")
	}
	caps, _ := agent["capabilities"].(map[string]any)
	if caps == nil {
		caps = map[string]any{}
	}
	caps["review"] = false
	agent["capabilities"] = caps
	s.mustDo(http.MethodPut, "/api/agents/Implement", agent, nil)
}

func (s *stack) createWorkflow(fixture bool) string {
	prompt := fmt.Sprintf("Use your shell tool to run exactly this one command and wait for it to finish:\n\n"+
		"sleep %d && echo {{vars.marker}} >> /tmp/e2e-marker.txt && cat /tmp/e2e-marker.txt\n\n"+
		"Do not run any other shell commands. Record the printed marker as the summary in set_implementation_result, "+
		"then call node_complete with status \"success\" and the same marker as the summary and handoff.", sleepSeconds)
	if fixture {
		prompt = "[GRASP_MOCK run={{vars.marker}} turn=restart]\n" + prompt
	}
	wf := map[string]any{
		"name":      "e2e-restart-" + randHex(3),
		"variables": []map[string]any{{"name": "marker", "type": "string", "ask": true, "required": true, "editable": true}},
		"nodes": []map[string]any{
			{"id": "input", "type": "input", "label": "input"},
			{"id": "work", "type": "agent", "label": "work",
				"caps":   map[string]any{"interaction": "auto", "reads": []string{"*"}},
				"config": map[string]any{"agent_profile": "Implement", "prompt": prompt}},
			{"id": "output", "type": "output", "label": "output"},
		},
		"edges": []map[string]any{
			{"id": "e1", "source": "input", "target": "work"},
			{"id": "e2", "source": "work", "target": "output"},
		},
	}
	var out struct {
		ID string `json:"id"`
	}
	s.mustDo(http.MethodPost, "/api/workflows", wf, &out)
	s.mustDo(http.MethodPost, "/api/workflows/"+out.ID+"/publish", nil, nil)
	return out.ID
}

func (s *stack) startRun(wfID, marker string) string {
	var out struct {
		ID string `json:"id"`
	}
	s.mustDo(http.MethodPost, "/api/workflows/"+wfID+"/runs", map[string]any{"inputs": map[string]any{"marker": marker}}, &out)
	return out.ID
}

type runDetail struct {
	Status         string                       `json:"status"`
	NodeRuns       map[string]json.RawMessage   `json:"nodeRuns"`
	NodeExecutions map[string][]json.RawMessage `json:"nodeExecutions"`
	Trace          []struct {
		NodeID string `json:"nodeId"`
		Event  string `json:"event"`
		Detail string `json:"detail"`
	} `json:"trace"`
}

func (r runDetail) hasTrace(node, event, contains string) bool {
	for _, tr := range r.Trace {
		if tr.NodeID == node && tr.Event == event && strings.Contains(tr.Detail, contains) {
			return true
		}
	}
	return false
}

func (r runDetail) traceSummary() string {
	parts := make([]string, 0, len(r.Trace))
	for _, tr := range r.Trace {
		parts = append(parts, tr.NodeID+":"+tr.Event)
	}
	return strings.Join(parts, " ")
}

func (s *stack) run(id string) runDetail {
	s.t.Helper()
	var r runDetail
	s.mustDo(http.MethodGet, "/api/runs/"+id, nil, &r)
	return r
}

func (s *stack) runStatus(id string) string { return s.run(id).Status }

func (s *stack) waitForCapacityQueue(runID string) {
	s.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		run := s.run(runID)
		switch run.Status {
		case "queued":
			if len(run.NodeExecutions["work"]) == 1 && len(s.runSandboxes(runID)) == 0 {
				return
			}
		case "failed", "completed", "cancelled":
			s.t.Fatalf("run %s became %s while all sandbox slots were occupied: %s", runID, run.Status, run.NodeRuns["work"])
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.t.Fatalf("run %s did not return to the queue after reaching sandbox capacity", runID)
}

func (s *stack) waitRunDone(id string, timeout time.Duration) runDetail {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		r := s.run(id)
		switch r.Status {
		case "completed", "failed", "cancelled":
			raw, _ := json.MarshalIndent(r, "", "  ")
			_ = os.WriteFile(filepath.Join(s.artifact, "run-"+id+".json"), raw, 0o644)
			return r
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("run %s still %q after %s", id, r.Status, timeout)
		}
		time.Sleep(3 * time.Second)
	}
}

func (s *stack) runSandboxes(runID string) []string {
	s.t.Helper()
	var views []struct {
		Name  string `json:"name"`
		RunID string `json:"runId"`
	}
	s.mustDo(http.MethodGet, "/api/sandboxes", nil, &views)
	var names []string
	for _, v := range views {
		if v.RunID == runID {
			names = append(names, v.Name)
		}
	}
	return names
}

func (s *stack) waitSandboxRunning(runID string, timeout time.Duration) string {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var views []struct {
			Name    string `json:"name"`
			Purpose string `json:"purpose"`
			Status  string `json:"status"`
			RunID   string `json:"runId"`
		}
		if s.getJSON("/api/sandboxes", &views) == nil {
			for _, v := range views {
				if v.Purpose == s.purpose && v.RunID == runID && v.Status == "running" {
					return v.Name
				}
			}
		}
		if st := s.runStatus(runID); st == "failed" || st == "cancelled" {
			s.t.Fatalf("run %s %s before its sandbox started", runID, st)
		}
		time.Sleep(2 * time.Second)
	}
	s.t.Fatalf("run %s sandbox not running after %s", runID, timeout)
	return ""
}

// container resolves a sandbox without depending on its installation prefix.
func container(sandbox string) string {
	out, err := exec.Command("docker", "ps", "-aq", "--filter", "label=sandbox-gateway.io/id="+sandbox).Output()
	if err != nil {
		return ""
	}
	ids := strings.Fields(string(out))
	if len(ids) == 1 {
		return ids[0]
	}
	return ""
}

func (s *stack) processRunning(sandbox, pattern string) bool {
	c := container(sandbox)
	return c != "" && exec.Command("docker", "exec", c, "pgrep", "-f", pattern).Run() == nil
}

func (s *stack) waitProcess(sandbox, pattern string, timeout time.Duration) {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if s.processRunning(sandbox, pattern) {
			return
		}
		time.Sleep(2 * time.Second)
	}
	s.t.Fatalf("%q never started in sandbox %s", pattern, sandbox)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
