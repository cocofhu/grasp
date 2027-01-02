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
//	docker build -f deploy/grasp/Dockerfile -t grasp:e2e .
//	cd internal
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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

const (
	e2eProject    = "grasp-e2e-restart"
	e2ePort       = "18081"
	e2eRunnerPort = "19899"
	sleepSeconds  = 97
	e2ePassword   = "fixture-restart-test-password"
)

type stack struct {
	t        *testing.T
	root     string
	api      string
	env      []string
	artifact string
	config   string
	client   *http.Client
	pool     string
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
	s := newStack(t)
	s.artifact = filepath.Join(s.artifact, e2eProject)
	if err := os.MkdirAll(s.artifact, 0o755); err != nil {
		t.Fatal(err)
	}
	s.writeSandboxLimit(1)
	s.up()

	markers := []string{"A-" + randHex(6), "B-" + randHex(6)}
	var model restartModel
	if fixtureURL != "" {
		model = s.configureRestartFixture(fixtureURL, markers...)
	} else {
		model = restartModel{apiKey: apiKey, provider: "deepseek", baseURL: "https://api.deepseek.com/v1", id: s.pickModel()}
	}
	s.onboard(model)
	project := s.createProject("Shared")
	other := s.createProject("Separate")
	a := s.createChat(project)
	b := s.createChat(project)
	if a.ID == b.ID || a.SandboxID == 0 || a.SandboxID != b.SandboxID || a.SpaceID != b.SpaceID {
		t.Fatalf("two chats must share the checkout and sandbox, got %+v and %+v", a, b)
	}
	guest := s.waitGuest(a.ID)
	if sibling := s.waitGuest(b.ID); sibling != guest {
		t.Fatalf("chat B uses %s, want %s", sibling, guest)
	}
	s.expectCapacityLimit(other)

	// Both live commands must survive the control plane restart independently.
	chats := []chatView{a, b}
	var receipts []admission
	for i, chat := range chats {
		text := fmt.Sprintf("Use the shell to execute the following command exactly once, then reply with only its output.\n%s", markerCommand(i, markers[i]))
		if fixtureURL != "" {
			text = fmt.Sprintf("[GRASP_MOCK run=%s turn=restart]\n%s", markers[i], text)
		}
		receipts = append(receipts, s.submit(chat.ID, text))
	}
	for i := range chats {
		s.waitProcess(guest, sleepPattern(i), 6*time.Minute)
	}

	s.compose("stop", "-t", "120", "grasp")
	s.checkExitTime()
	for i := range chats {
		if !s.processRunning(guest, sleepPattern(i)) {
			t.Fatalf("tool in chat %d stopped with the control plane", i)
		}
	}
	s.compose("up", "-d", "--wait", "grasp")
	s.login()
	s.checkAssistantGrants()
	s.expectCapacityLimit(other)
	for i, chat := range chats {
		if name := s.waitGuest(chat.ID); name != guest {
			t.Fatalf("chat %d switched from %s to %s after restart", i, guest, name)
		}
		s.checkReceipt(chat.ID, receipts[i])
	}
	for i, chat := range chats {
		s.waitReply(chat.ID, markers[i], markers[1-i])
		out, err := exec.Command("docker", "exec", container(guest), "cat", markerFile(markers[i])).Output()
		if err != nil || strings.TrimSpace(string(out)) != markers[i] {
			t.Fatalf("chat %d side effect must occur once, got %q (%v)", i, out, err)
		}
	}
	s.mustDo(http.MethodPost, "/api/conversations/"+a.ID+"/close", nil, nil)
	if name := s.waitGuest(b.ID); name != guest {
		t.Fatal("closing one chat affected the other")
	}
	// The new limit takes effect only when the server is replaced.
	s.writeSandboxLimit(2)
	s.expectCapacityLimit(other)
	s.compose("up", "-d", "--no-deps", "--force-recreate", "--wait", "grasp")
	s.login()
	if name := s.waitGuest(b.ID); name != guest {
		t.Fatal("changing the sandbox limit replaced the existing sandbox")
	}
	if name := s.waitGuest(s.createChat(other).ID); name == guest {
		t.Fatal("separate projects share the same sandbox")
	}
}

func markerFile(marker string) string { return "/tmp/e2e-" + marker + ".txt" }
func sleepPattern(i int) string       { return fmt.Sprintf("^sleep %d$", sleepSeconds+i) }
func markerCommand(i int, marker string) string {
	return fmt.Sprintf("sleep %d && echo %s >> %s && cat %s", sleepSeconds+i, marker, markerFile(marker), markerFile(marker))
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
	pool := "restart-" + randHex(6)
	data := t.TempDir()
	if out, err := exec.Command("bash", filepath.Join(root, "scripts/runner-tls.sh"), filepath.Join(data, "runner-tls")).CombinedOutput(); err != nil {
		t.Fatalf("Runner TLS: %s %v", out, err)
	}
	for _, name := range []string{"sandbox", "gateway"} {
		keys := filepath.Join(data, "secrets")
		if err := os.MkdirAll(keys, 0o700); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(keys, name)).CombinedOutput(); err != nil {
			t.Fatalf("test SSH key: %s %v", out, err)
		}
	}
	password := randHex(24)
	s := &stack{
		pool:   pool,
		config: filepath.Join(data, "config.yaml"),
		t:      t, root: root, api: "http://127.0.0.1:" + e2ePort, artifact: artifact,
		env: append(os.Environ(),
			"COMPOSE_PROJECT_NAME="+e2eProject+"-"+randHex(5),
			"GRASP_LOCAL_POSTGRES_PORT=15433", "GRASP_PG_ADMIN_PASSWORD="+randHex(32),
			"GRASP_PG_SERVER_PASSWORD="+randHex(32), "GRASP_PG_GATEWAY_PASSWORD="+randHex(32),
			"COMPOSE_PROFILES=local-s3", "GRASP_LOCAL_S3_PORT=19001", "GRASP_LOCAL_S3_SECRET="+password,
			"GRASP_STORAGE_S3_BUCKET=grasp", "GRASP_STORAGE_S3_PATH_STYLE=true",
			"GRASP_STORAGE_S3_ENDPOINT=http://127.0.0.1:19001", "GRASP_STORAGE_S3_ACCESS_KEY_ID=grasp",
			"GRASP_STORAGE_S3_SECRET_ACCESS_KEY="+password,
			"GRASP_IMAGE="+image,
			"GRASP_PORT="+e2ePort,
			"SBGW_RUNNER_PORT="+e2eRunnerPort,
			"GRASP_GATEWAY_SECRET="+randHex(32), "SBGW_POOL_ID="+pool, "GRASP_LOCALDATA_DIR="+data,
			"GRASP_SECRETS_KEY="+base64.StdEncoding.EncodeToString(secret),
			"GRASP_DOCTOR_TOKEN="+randHex(32),
		),
	}
	jar, _ := cookiejar.New(nil)
	s.client = &http.Client{Jar: jar}
	t.Cleanup(s.down)
	return s
}

func (s *stack) writeSandboxLimit(limit int) {
	s.t.Helper()
	cfg := fmt.Sprintf("sandbox:\n  max_sandboxes: %d\n", limit)
	if err := os.WriteFile(s.config, []byte(cfg), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stack) compose(args ...string) string {
	s.t.Helper()
	full := append([]string{"compose", "-f", "compose.release.yaml", "-f", "internal/e2e/compose.e2e.yaml"}, args...)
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

// Measure the control plane itself. Compose starts a new process and discovers
// containers before signalling the server, which can dominate on busy hosts.
func (s *stack) checkExitTime() {
	s.t.Helper()
	logs := s.compose("logs", "--no-log-prefix", "--no-color", "grasp")
	var signal, exit time.Time
	for _, line := range strings.Split(logs, "\n") {
		var event struct {
			Msg string
			TS  time.Time
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event.Msg {
		case "signal received":
			signal = event.TS
		case "exit":
			exit = event.TS
		}
	}
	if signal.IsZero() || exit.Before(signal) {
		s.t.Fatal("control plane did not log an orderly shutdown")
	}
	if d := exit.Sub(signal); d > 8*time.Second {
		s.t.Fatalf("control plane took %s to stop, want a fast exit", d)
	}
}

func (s *stack) up() {
	s.t.Helper()
	s.compose("up", "-d", "--wait")
	// Both services define a sandboxes table, with different columns.
	for _, name := range []string{"grasp", "grasp_gateway"} {
		query := "SELECT tableowner FROM pg_tables WHERE schemaname = 'public' AND tablename = 'sandboxes'"
		owner := s.compose("exec", "-T", "postgres", "psql", "-XAt", "-U", name, "-d", name, "-c", query)
		if strings.TrimSpace(owner) != name {
			s.t.Fatalf("missing independently owned sandboxes table in %s", name)
		}
	}
	code := strings.TrimSpace(s.compose("exec", "-T", "grasp", "/app/grasp-server", "setup-code"))
	if decoded, err := hex.DecodeString(code); err != nil || len(decoded) != 32 {
		s.t.Fatal("setup-code did not return a valid installation code on stdout")
	}
	s.mustDo(http.MethodPost, "/api/auth/setup", map[string]any{
		"username": "admin", "password": e2ePassword, "setupCode": code,
	}, nil)
}

func (s *stack) login() {
	s.t.Helper()
	s.mustDo(http.MethodPost, "/api/auth/login", map[string]any{"username": "admin", "password": e2ePassword}, nil)
}

func (s *stack) down() {
	cmd := exec.Command("docker", "compose", "-f", "compose.release.yaml", "-f", "internal/e2e/compose.e2e.yaml", "logs", "--no-color", "--timestamps")
	cmd.Dir, cmd.Env = s.root, s.env
	if out, err := cmd.CombinedOutput(); err == nil {
		_ = os.WriteFile(filepath.Join(s.artifact, "compose.log"), out, 0o644)
	}
	// The gateway knows every sandbox it created, including ones the control
	// plane already let go of.
	ids, err := s.poolSandboxes()
	if err != nil {
		s.t.Logf("could not list sandboxes during cleanup: %v", err)
	}
	for _, id := range ids {
		c := container(id)
		if c != "" {
			if out, err := exec.Command("docker", "logs", "--timestamps", c).CombinedOutput(); err == nil {
				_ = os.WriteFile(filepath.Join(s.artifact, "sandbox-"+id+".log"), out, 0o644)
			}
		}
		if c != "" {
			_ = exec.Command("docker", "rm", "-f", c).Run()
		}
	}
	cmd = exec.Command("docker", "compose", "-f", "compose.release.yaml", "-f", "internal/e2e/compose.e2e.yaml", "down", "--volumes", "--remove-orphans", "-t", "5")
	cmd.Dir, cmd.Env = s.root, s.env
	_ = cmd.Run()
}

func (s *stack) poolSandboxes() ([]string, error) {
	out, err := exec.Command("docker", "ps", "-a", "--filter", "label=grasp.gateway.id="+s.pool, "--format", `{{.Label "sandbox-gateway.io/id"}}`).Output()
	return strings.Fields(string(out)), err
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
// calls must complete in each chat before it can reply.
func (s *stack) configureRestartFixture(endpoint string, markers ...string) restartModel {
	s.t.Helper()
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme != "http" || base.Hostname() != "127.0.0.1" || base.Port() == "" {
		s.t.Fatal("restart model fixture must listen on an explicit loopback port")
	}
	scenarios := make([]map[string]any, 0, len(markers))
	for i, marker := range markers {
		command := markerCommand(i, marker)
		scenarios = append(scenarios, map[string]any{
			"id": marker,
			"turns": []map[string]any{{
				"id": "restart", "reply": marker,
				"actions": []map[string]any{
					{"kind": "shell", "command": command, "expect": []string{marker}},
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
	if code, err := s.do(http.MethodPost, "/api/installation/credentials", map[string]any{
		"purpose": "model_api", "issuer": model.provider, "name": "E2E model key", "value": model.apiKey,
	}, &credential); err != nil {
		s.t.Fatalf("create model credential failed with status %d", code)
	}
	if credential.ID == "" {
		s.t.Fatal("created model credential has no id")
	}
	s.mustDo(http.MethodPost, "/api/installation/model-connections", map[string]any{
		"name": "E2E model service", "providerId": model.provider,
		"protocol": "openai-chat-completions", "baseUrl": model.baseURL,
		"credentialId": credential.ID, "auth": map[string]any{"scheme": "bearer"},
		"models": []map[string]any{{"id": model.id, "source": "manual", "capabilities": map[string]bool{"toolCalls": true}}},
	}, &connection)
	if connection.ID == "" {
		s.t.Fatal("created model connection has no id")
	}
	s.mustDo(http.MethodPost, "/api/installation/model-configurations", map[string]any{
		"name": "E2E OpenCode model", "backend": "opencode",
		"binding": map[string]any{"kind": "connection", "connectionId": connection.ID, "modelId": model.id},
	}, &configuration)
	if configuration.ID == "" {
		s.t.Fatal("created model configuration has no id")
	}
	body := map[string]any{
		"modelConfigurationId": configuration.ID,
		"language":             "en",
	}
	s.mustDo(http.MethodPost, "/api/installation/bootstrap-onboarding", body, nil)
	var agent map[string]any
	s.mustDo(http.MethodGet, "/api/agents/Assistant", nil, &agent)
	binding, _ := agent["modelBinding"].(map[string]any)
	if agent["acpBackend"] != "opencode" || binding["kind"] != "configuration" || binding["configurationId"] != configuration.ID {
		s.t.Fatal("onboarding did not bind the Agent to the selected OpenCode model configuration")
	}
	s.assertAssistantGrants(agent)
}

func (s *stack) checkAssistantGrants() {
	var agent map[string]any
	s.mustDo(http.MethodGet, "/api/agents/Assistant", nil, &agent)
	s.assertAssistantGrants(agent)
}

func (s *stack) assertAssistantGrants(agent map[string]any) {
	s.t.Helper()
	caps, _ := agent["capabilities"].(map[string]any)
	tools, _ := caps["tools"].([]any)
	wantTools := []any{
		"ask_question", "ask_form", "get_history", "set_preview",
		"pin_artifact", "list_artifacts", "get_artifact",
		"register_artifact", "send_artifact", "read_reference",
	}
	if !slices.Equal(tools, wantTools) {
		s.t.Fatalf("unexpected Assistant grants: got %v, want %v", tools, wantTools)
	}
}

type chatView struct {
	ID, ProjectID, SpaceID, Status, Error string
	SandboxID                             uint
	Sandbox                               *struct{ Name, Status string }
}

type admission struct {
	ClientID, UserMsgID string
}

func (s *stack) createProject(name string) string {
	s.t.Helper()
	var result struct{ ID string }
	s.mustDo(http.MethodPost, "/api/projects", map[string]any{"name": name, "requestId": uuid.NewString()}, &result)
	if result.ID == "" {
		s.t.Fatal("empty project ID")
	}
	return result.ID
}

func chatRequest(project string) map[string]any {
	return map[string]any{"projectId": project, "agentName": "Assistant", "requestId": uuid.NewString()}
}

func (s *stack) createChat(project string) chatView {
	s.t.Helper()
	var result chatView
	s.mustDo(http.MethodPost, "/api/conversations", chatRequest(project), &result)
	if result.ID == "" || result.ProjectID != project || result.SpaceID == "" {
		s.t.Fatalf("missing chat binding: %+v", result)
	}
	return result
}

func (s *stack) expectCapacityLimit(other string) {
	s.t.Helper()
	if code, err := s.do(http.MethodPost, "/api/conversations", chatRequest(other), nil); code != http.StatusConflict {
		s.t.Fatalf("second project got HTTP %d (%v), want capacity conflict", code, err)
	}
}

// compose.release.yaml names the gateway "local". Grasp qualifies each
// sandbox name with this binding, while Docker labels carry the native ID.
func nativeSandboxID(pool, name string, ids []string) (string, error) {
	for _, id := range ids {
		if id != "" && "gw_"+pool+"_"+base64.RawURLEncoding.EncodeToString([]byte(id)) == name {
			return id, nil
		}
	}
	return "", fmt.Errorf("sandbox %q missing from the Runner inventory", name)
}

func TestRestartReattachNativeSandboxID(t *testing.T) {
	ids := []string{"first", "second"}
	for _, id := range ids {
		got, err := nativeSandboxID("local", sandboxtest.LocalID(id), ids)
		if err != nil || got != id {
			t.Fatalf("resolved %q to %q: %v", id, got, err)
		}
	}
	for _, name := range []string{"first", sandboxtest.LocalID("missing")} {
		if _, err := nativeSandboxID("local", name, ids); err == nil {
			t.Fatalf("matched unbound or unknown sandbox %q", name)
		}
	}
}

func (s *stack) waitGuest(id string) string {
	s.t.Helper()
	var view chatView
	deadline := time.Now().Add(6 * time.Minute)
	for time.Now().Before(deadline) {
		if err := s.getJSON("/api/conversations/"+id, &view); err == nil {
			switch view.Status {
			case "running":
				if view.Sandbox != nil && view.Sandbox.Name != "" && view.Sandbox.Status == "running" {
					ids, err := s.poolSandboxes()
					if err != nil {
						s.t.Fatalf("chat %s: %v", id, err)
					}
					native, err := nativeSandboxID(s.pool, view.Sandbox.Name, ids)
					if err != nil {
						s.t.Fatalf("chat %s: %v", id, err)
					}
					return native
				}
			case "error", "closed", "stopped":
				s.t.Fatalf("chat %s unexpectedly %s: %s", id, view.Status, view.Error)
			}
		}
		time.Sleep(time.Second)
	}
	s.t.Fatalf("sandbox never ready for chat %+v", view)
	return ""
}

func (s *stack) submit(id, text string) admission {
	s.t.Helper()
	resp := admission{ClientID: uuid.NewString()}
	s.mustDo(http.MethodPost, "/api/conversations/"+id+"/turns", map[string]any{
		"text": text, "clientMessageId": resp.ClientID,
	}, &resp)
	s.checkReceipt(id, resp)
	return resp
}

func (s *stack) checkReceipt(id string, want admission) {
	s.t.Helper()
	var receipt struct{ State, UserMsgID string }
	s.mustDo(http.MethodGet, "/api/conversations/"+id+"/receipts/"+want.ClientID, nil, &receipt)
	if want.UserMsgID == "" || receipt.State != "accepted" || receipt.UserMsgID != want.UserMsgID {
		s.t.Fatalf("chat %s receipt %+v, expected acknowledgement %+v", id, receipt, want)
	}
}

func (s *stack) waitReply(id, want, forbidden string) {
	s.t.Helper()
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		var page struct {
			Messages []struct{ Role, Content, Status, Error string }
			HasMore  bool
		}
		s.mustDo(http.MethodGet, "/api/conversations/"+id+"/messages", nil, &page)
		if page.HasMore {
			s.t.Fatalf("unexpected additional history in chat %s", id)
		}
		var prompts, replies int
		for _, m := range page.Messages {
			if strings.Contains(m.Content, forbidden) {
				s.t.Fatalf("chat %s contains sibling content", id)
			}
			switch m.Role {
			case "user":
				prompts++
			case "assistant":
				if m.Status == "failed" || m.Status == "stopped" {
					s.t.Fatalf("chat %s unexpectedly %s: %s", id, m.Status, m.Error)
				}
				if m.Status == "ok" && strings.Contains(m.Content, want) {
					replies++
				}
			}
		}
		if replies > 0 {
			if prompts != 1 || replies != 1 {
				s.t.Fatalf("chat %s transcript has %d prompts and %d replies", id, prompts, replies)
			}
			return
		}
		time.Sleep(2 * time.Second)
	}
	s.t.Fatalf("chat %s did not complete the original turn", id)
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
