// Package sandboxtest provides an in-memory fake of the sandbox-gateway REST
// control plane for tests. It replaces the old docker-CLI stub: a test builds a
// FakeGateway, hands its Client() to sandbox.NewManager, and drives sandbox
// statuses/endpoints without a real gateway or Docker. Data-plane (SSH exec/
// files) can be supplied by Commands.Run on the same fixture.
package sandboxtest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

const runningStatus = "running"

const managedLabel = "grasp.managed"

// InstallationID is the owner of workloads pre-seeded with SetStatus.
const InstallationID = "fixture-installation"

// DefaultImage is the image the fake gateway owns and reports.
const DefaultImage = "fake-gateway-default:test"

// record is one sandbox the fake gateway knows about.
type record struct {
	released  bool
	id        string
	status    string // gateway vocab: "running"/"stopped"/"pending"/"error"
	image     string
	labels    map[string]string
	env       map[string]string
	endpoints map[string]string
	logs      string // canned PID1 stdout/stderr for GET …/logs
	workspace string
	ticket    string
	ide       string
	managed   string
	ssh       string
}

// FakeGateway is an httptest-backed stand-in for the sandbox-gateway. Zero
// value is not usable; construct with New.
type FakeGateway struct {
	bootstrap *link.Bootstrap
	Commands  Commands
	Busy      func() bool
	Activity  func() (gateway.GuestActivity, error)
	Server    *httptest.Server

	mu   sync.Mutex
	recs map[string]*record
	seq  int

	// Tunables (set before the calls they affect).
	RuntimeBinding string // a supplied launch identifies a connected Runner while running
	ACPPort        int    // session endpoint port for created/seeded sandboxes (0 -> 34567)
	FailCreate     bool   // POST /sandboxes returns 500
	FailList       bool   // GET /sandboxes returns 500
	FailGet        bool   // GET /sandboxes/:id returns 500
	FailLogs       bool   // GET /sandboxes/:id/logs returns 500
	FailStatus     bool   // GET /sandboxes/:id/status returns 503
	FailStart      bool   // POST /sandboxes/:id/start returns 500
	FailStop       bool   // Reject the initial stop request.
	NoFileStop     bool   // Report no guarded file stop support.
	FailDelete     bool   // DELETE /sandboxes/:id returns 500 without removing its status

	// PausePending makes stop and start return a confirmed pending pause. Use
	// SetPausePending once requests may be in flight.
	PausePending bool
	// FailStartTimes makes the next N POST /sandboxes/:id/start calls return 500.
	FailStartTimes int
	// Driver is reported by GET /healthz (empty -> "docker").
	Driver        gateway.Driver
	BeforeCreate  func()
	OnStart       func(gateway.GWStartOptions)
	OnStop        func()
	OnConfirmStop func()

	ListCalls int // number of GET /sandboxes (list) calls served
}

// New starts a fake gateway and registers cleanup on the test.
func New(t *testing.T) *FakeGateway {
	t.Helper()
	fg := &FakeGateway{recs: map[string]*record{}}
	fg.Server = httptest.NewServer(http.HandlerFunc(fg.handle))
	t.Cleanup(fg.Server.Close)
	return fg
}

// Client returns a gateway client wired to this fake (no auth).
func (fg *FakeGateway) Client() *gateway.GatewayClient {
	return gateway.NewPoolClient("local", "", fg.Server.URL, http.DefaultTransport, &fixtureServices{owner: fg})
}

// Client attaches the test control handler to a synthetic service directory.
func Client(url, key string) *gateway.GatewayClient {
	f := &fixtureServices{}
	return gateway.NewPoolClient("local", key, url, http.DefaultTransport, f)
}

// Keep the control response and all service streams on the same launch.
// The default binding alone does not mean the fixture has a connected Runner.
func (fg *FakeGateway) runtimeBinding(native string) string {
	if fg.RuntimeBinding != "" {
		return fg.RuntimeBinding
	}
	return "launch-" + native
}

type fixtureServices struct{ owner *FakeGateway }

func (f *fixtureServices) OpenStream(ctx context.Context, native, binding string, target link.Target) (net.Conn, error) {
	if f.owner == nil || !target.Valid() || binding != f.owner.runtimeBinding(native) {
		return nil, link.ErrService
	}
	f.owner.mu.Lock()
	rec := f.owner.recs[native]
	var addr string
	if rec != nil && rec.status == runningStatus {
		switch target.Service {
		case link.SSH, link.Terminal:
			addr = rec.ssh
		case link.IDE:
			addr = rec.ide
		case link.Managed:
			addr = rec.managed
		case link.Application:
			addr = rec.endpoints[strconv.Itoa(int(target.Port))]
		}
	}
	f.owner.mu.Unlock()
	if addr == "" {
		return nil, link.ErrOffline
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
}

func (f *fixtureServices) Resolve(sb *gateway.GWSandbox, _ string) (*gateway.GWSandbox, error) {
	return sb, nil
}
func (f *fixtureServices) Activity(context.Context, string, string) (gateway.GuestActivity, error) {
	if f.owner != nil && f.owner.Activity != nil {
		return f.owner.Activity()
	}
	return gateway.GuestActivity{Model: f.owner != nil && f.owner.Busy != nil && f.owner.Busy()}, nil
}

// LocalID is the sandbox identifier stored by Grasp for a test gateway record.
func LocalID(native string) string {
	return "gw_local_" + base64.RawURLEncoding.EncodeToString([]byte(native))
}

func nativeID(id string) string {
	if label, ok := strings.CutPrefix(id, "gw_local_"); ok {
		native, err := base64.RawURLEncoding.DecodeString(label)
		if err != nil {
			panic(err)
		}
		return string(native)
	}
	return id
}

// LastBatch returns the last accepted control handoff.
func (fg *FakeGateway) LastBatch() *link.Bootstrap {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	return fg.bootstrap
}

// LastCreateEnv returns a copy of the most recently created sandbox env.
func (fg *FakeGateway) LastCreateEnv() map[string]string {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	var latest *record
	for _, rec := range fg.recs {
		if latest == nil || rec.id > latest.id {
			latest = rec
		}
	}
	if latest == nil {
		return nil
	}
	out := make(map[string]string, len(latest.env))
	maps.Copy(out, latest.env)
	return out
}

func (fg *FakeGateway) acpPort() int {
	if fg.ACPPort > 0 {
		return fg.ACPPort
	}
	return 34567
}

func (fg *FakeGateway) endpointsFor() map[string]string {
	eps := map[string]string{
		"session": fmt.Sprintf("127.0.0.1:%d", fg.acpPort()),
	}
	return eps
}

// SetStatus registers/updates a sandbox by id with a gateway-vocab status
// ("running"/"stopped"/…). Ids registered this way appear in List (with the
// grasp.managed label) and answer Get/status, so a test can pre-seed DB
// rows whose Name is the sandbox id. Empty status removes the record.
func (fg *FakeGateway) SetStatus(id, status string) {
	id = nativeID(id)
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if status == "" {
		delete(fg.recs, id)
		return
	}
	r := fg.recs[id]
	if r == nil {
		r = &record{id: id, workspace: "/root/workspace", labels: map[string]string{managedLabel: InstallationID, "grasp.gateway.id": "local"}, endpoints: fg.endpointsFor()}
		fg.recs[id] = r
	}
	r.status = status
}

// SetPausePending changes PausePending while requests may be in flight.
func (fg *FakeGateway) SetPausePending(pending bool) {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	fg.PausePending = pending
}

// SetLabel sets a single label on an existing seeded sandbox (no-op if missing).
func (fg *FakeGateway) SetLabel(id, key, value string) {
	id = nativeID(id)
	fg.mu.Lock()
	defer fg.mu.Unlock()
	rec := fg.recs[id]
	if rec == nil {
		return
	}
	if rec.labels == nil {
		rec.labels = map[string]string{}
	}
	rec.labels[key] = value
}

// Has reports whether the fake still knows about id (not yet Destroyed).
func (fg *FakeGateway) Has(id string) bool {
	id = nativeID(id)
	fg.mu.Lock()
	defer fg.mu.Unlock()
	return fg.recs[id] != nil
}

// Seed registers a running sandbox by id (convenience for SetStatus(id,"running")).
func (fg *FakeGateway) SeedSession(id, addr string) {
	fg.Seed(id)
	fg.SetEndpoints(id, map[string]string{"session": addr})
}

func (fg *FakeGateway) Seed(id string) { fg.SetStatus(id, runningStatus) }

// SetLogs sets canned PID1 logs returned by GET /sandboxes/:id/logs.
func (fg *FakeGateway) SetLogs(id, content string) {
	id = nativeID(id)
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if rec := fg.recs[id]; rec != nil {
		rec.logs = content
	}
}

// ServeIDE attaches an editor fixture without advertising any address.
func (fg *FakeGateway) ServeIDE(id, addr string) {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	fg.recs[nativeID(id)].ide = addr
}

// ServeManaged routes the named Runner stream without advertising a port.
func (fg *FakeGateway) ServeManaged(id, addr string) {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	fg.recs[nativeID(id)].managed = addr
}

// SetEndpoints overrides the remaining adapters of a seeded sandbox.
func (fg *FakeGateway) SetEndpoints(id string, endpoints map[string]string) {
	id = nativeID(id)
	fg.mu.Lock()
	defer fg.mu.Unlock()
	rec := fg.recs[id]
	if rec == nil {
		return
	}
	cp := make(map[string]string, len(endpoints))
	maps.Copy(cp, endpoints)
	rec.endpoints = cp
}

func (fg *FakeGateway) handle(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/sandboxes"), "/"), "/")
	// parts: [] for collection, [id], [id, "status"], [id, "stop"|"start"].
	switch {
	case (r.URL.Path == "/healthz" || r.URL.Path == "/api/v1/capabilities") && r.Method == http.MethodGet:
		fg.describe(w, r.URL.Path)
	case r.URL.Path == "/api/v1/reservations/close" && r.Method == http.MethodPost:
		var req struct{ Installation, Name string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Installation == "" || req.Name == "" {
			http.Error(w, "invalid reservation", http.StatusBadRequest)
			return
		}
		fg.mu.Lock()
		defer fg.mu.Unlock()
		for _, rec := range fg.recs {
			if rec.labels[managedLabel] == req.Installation && rec.labels[gateway.CorrelationNameKey()] == req.Name {
				writeJSON(w, map[string]bool{"closed": false})
				return
			}
		}
		writeJSON(w, map[string]bool{"closed": true})
	case r.URL.Path == "/api/v1/sandboxes" && r.Method == http.MethodPost:
		fg.create(w, r)
	case r.URL.Path == "/api/v1/sandboxes" && r.Method == http.MethodGet:
		fg.list(w)
	case len(parts) == 1 && parts[0] != "" && r.Method == http.MethodGet:
		fg.get(w, parts[0])
	case len(parts) == 1 && parts[0] != "" && r.Method == http.MethodDelete:
		fg.delete(w, parts[0])
	case len(parts) == 2 && sandboxRoute(parts[1]) == routeStatus && r.Method == http.MethodGet:
		fg.status(w, parts[0])
	case len(parts) == 2 && (sandboxRoute(parts[1]) == routeStop || sandboxRoute(parts[1]) == routePrepareStop || sandboxRoute(parts[1]) == routeConfirmStop || sandboxRoute(parts[1]) == routeStart) && r.Method == http.MethodPost:
		fg.stopStart(w, r, parts[0], sandboxRoute(parts[1]))
	case len(parts) == 2 && sandboxRoute(parts[1]) == routeLogs && r.Method == http.MethodGet:
		fg.logs(w, parts[0])
	default:
		http.NotFound(w, r)
	}
}

func (fg *FakeGateway) describe(w http.ResponseWriter, path string) {
	fg.mu.Lock()
	driver, disabled := fg.Driver, fg.NoFileStop
	fg.mu.Unlock()
	if driver == gateway.DriverUnset {
		driver = gateway.DriverDocker
	}
	if path == "/healthz" {
		writeJSON(w, map[string]string{"status": "ok", "driver": string(driver)})
		return
	}
	guarded := !disabled && (driver == gateway.DriverDocker || driver == gateway.DriverKubernetes)
	writeJSON(w, map[string]any{
		"version": 2, "driver": driver, "defaultImage": DefaultImage,
		"capabilities": map[string]bool{"guardedFileStop": guarded},
	})
}

func (fg *FakeGateway) create(w http.ResponseWriter, r *http.Request) {
	if fg.FailCreate {
		http.Error(w, "create failed", http.StatusInternalServerError)
		return
	}
	var raw map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&raw)
	if _, ok := raw["image"]; ok {
		http.Error(w, "image is owned by the gateway", http.StatusBadRequest)
		return
	}
	var req struct {
		Labels       map[string]string `json:"labels"`
		Env          map[string]string `json:"env"`
		WorkspaceDir string            `json:"workspaceDir"`
	}
	body, _ := json.Marshal(raw)
	_ = json.Unmarshal(body, &req)
	if fg.BeforeCreate != nil {
		fg.BeforeCreate()
	}
	fg.mu.Lock()
	fg.bootstrap = nil
	if data := raw["bootstrap"]; data != nil {
		_ = json.Unmarshal(data, &fg.bootstrap)
	}
	fg.seq++
	id := fmt.Sprintf("gw-sb-%03d", fg.seq)
	rec := &record{
		id: id, status: runningStatus, image: DefaultImage, labels: req.Labels,
		env: req.Env, endpoints: fg.endpointsFor(), workspace: req.WorkspaceDir,
	}
	fg.recs[id] = rec
	fg.mu.Unlock()
	writeJSON(w, fg.dto(rec))
}

func (fg *FakeGateway) list(w http.ResponseWriter) {
	fg.mu.Lock()
	fg.ListCalls++
	if fg.FailList {
		fg.mu.Unlock()
		http.Error(w, "list failed", http.StatusInternalServerError)
		return
	}
	out := struct {
		Sandboxes []map[string]any `json:"sandboxes"`
	}{Sandboxes: []map[string]any{}}
	for _, rec := range fg.recs {
		out.Sandboxes = append(out.Sandboxes, fg.dto(rec))
	}
	fg.mu.Unlock()
	writeJSON(w, out)
}

func (fg *FakeGateway) get(w http.ResponseWriter, id string) {
	if fg.FailGet {
		http.Error(w, "get failed", http.StatusInternalServerError)
		return
	}
	fg.mu.Lock()
	rec := fg.recs[id]
	var out map[string]any
	if rec != nil {
		out = fg.dto(rec)
	}
	fg.mu.Unlock()
	if rec == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, out)
}

func (fg *FakeGateway) delete(w http.ResponseWriter, id string) {
	if fg.FailDelete {
		http.Error(w, "snapshot cleanup pending", http.StatusInternalServerError)
		return
	}
	fg.mu.Lock()
	delete(fg.recs, id)
	fg.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (fg *FakeGateway) status(w http.ResponseWriter, id string) {
	if fg.FailStatus {
		http.Error(w, "status temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	fg.mu.Lock()
	rec := fg.recs[id]
	var st string
	if rec != nil {
		st = rec.status
	}
	fg.mu.Unlock()
	if rec == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]string{"status": st})
}

func (fg *FakeGateway) stopStart(w http.ResponseWriter, r *http.Request, id string, action sandboxRoute) {
	fg.mu.Lock()
	pending := fg.PausePending
	fg.mu.Unlock()
	if pending {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error_code":"pause_pending"}`))
		return
	}
	switch action {
	case routeStart:
		fg.start(w, r, id)
	case routeStop:
		fg.stop(w, r, id, false)
	case routePrepareStop:
		fg.stop(w, r, id, true)
	case routeConfirmStop:
		fg.confirmFileStop(w, r, id)
	default:
		http.NotFound(w, r)
	}
}

func (fg *FakeGateway) start(w http.ResponseWriter, r *http.Request, id string) {
	fg.mu.Lock()
	fail := fg.FailStart || fg.FailStartTimes > 0
	if !fg.FailStart && fg.FailStartTimes > 0 {
		fg.FailStartTimes--
	}
	fg.mu.Unlock()
	if fail {
		http.Error(w, "resume failed", http.StatusInternalServerError)
		return
	}
	var opts gateway.GWStartOptions
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&opts)
		if fg.OnStart != nil {
			fg.OnStart(opts)
		}
	}
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if rec := fg.recs[id]; rec != nil {
		if fg.Driver != gateway.DriverE2B && opts.RestoreEnv != nil {
			if rec.env == nil {
				rec.env = map[string]string{}
			}
			for _, key := range opts.ReplaceEnvKeys {
				delete(rec.env, key)
			}
			maps.Copy(rec.env, opts.RestoreEnv)
		}
		rec.released, rec.ticket, rec.status = false, "", runningStatus
	}
	w.WriteHeader(http.StatusOK)
}

func (fg *FakeGateway) stop(w http.ResponseWriter, r *http.Request, id string, prepare bool) {
	if fg.OnStop != nil {
		fg.OnStop()
	}
	if fg.FailStop {
		http.Error(w, "stop failed", http.StatusInternalServerError)
		return
	}
	fg.mu.Lock()
	defer fg.mu.Unlock()
	rec := fg.recs[id]
	if prepare {
		if rec == nil {
			http.NotFound(w, r)
			return
		}
		rec.ticket = rand.Text()
		writeJSON(w, map[string]any{"ticket": rec.ticket, "seal": rec.status == runningStatus})
		return
	}
	if rec != nil {
		rec.released, rec.ticket, rec.status = fg.Driver != gateway.DriverE2B, "", "stopped"
	}
	w.WriteHeader(http.StatusOK)
}

func (fg *FakeGateway) confirmFileStop(w http.ResponseWriter, r *http.Request, id string) {
	if fg.OnConfirmStop != nil {
		fg.OnConfirmStop()
	}
	var opts struct{ Ticket string }
	fg.mu.Lock()
	defer fg.mu.Unlock()
	rec := fg.recs[id]
	if rec == nil || json.NewDecoder(r.Body).Decode(&opts) != nil || opts.Ticket == "" || opts.Ticket != rec.ticket {
		http.Error(w, "stale file stop", http.StatusConflict)
		return
	}
	rec.released, rec.ticket, rec.status = fg.Driver != gateway.DriverE2B, "", "stopped"
	w.WriteHeader(http.StatusOK)
}

func (fg *FakeGateway) logs(w http.ResponseWriter, id string) {
	if fg.FailLogs {
		http.Error(w, "logs failed", http.StatusInternalServerError)
		return
	}
	fg.mu.Lock()
	rec := fg.recs[id]
	var content string
	if rec != nil {
		content = rec.logs
	}
	fg.mu.Unlock()
	if rec == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]string{"content": content})
}

func (fg *FakeGateway) dto(rec *record) map[string]any {
	keys := make([]string, 0, len(rec.env))
	for key := range rec.env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return map[string]any{
		"workloadReleased": rec.released,
		"envKeys":          keys,
		"workspaceDir":     rec.workspace,
		"runtimeBinding":   fg.runtimeBinding(rec.id),
		"runnerOnline":     fg.RuntimeBinding != "" && rec.status == runningStatus,
		"id":               rec.id,
		"name":             rec.id,
		"status":           rec.status,
		"image":            rec.image,
		"endpoints":        rec.endpoints,
		"labels":           rec.labels,
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (*fixtureServices) DialTurn(ctx context.Context, s *gateway.Sandbox, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
}
