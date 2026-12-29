package e2b

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"sandbox-gateway/internal/driver"
)

// lifecycleProvider exercises the real HTTP client, envd upload/Connect framing,
// provider and guest service responses are fixtures; no provider API is called.
type lifecycleProvider struct {
	getRequests                                                                                    int
	mu                                                                                             sync.Mutex
	server                                                                                         *httptest.Server
	sandboxes                                                                                      map[string]*sandboxWire
	files                                                                                          map[string][]byte
	env                                                                                            map[string]string
	command                                                                                        string
	created, deleted, connected, paused, renewed                                                   int
	connectFailures                                                                                int
	createStatus, getStatus, deleteStatus, uploadStatus, processStatus, pauseStatus, connectStatus int
	pauseErrorBody                                                                                 string
	ready                                                                                          bool
	capacity                                                                                       int64
	marker                                                                                         string
	capacitySeen                                                                                   chan struct{}
	resourceMismatch                                                                               bool
	partialCreate                                                                                  bool
	logs                                                                                           string
	beforeRequest                                                                                  func(*http.Request)
	// maxEndAt caps renewals like E2B's per-team maximum sandbox length.
	maxEndAt                                                                    time.Time
	autoPause                                                                   bool
	snapshots                                                                   map[string]*lifecycleSnapshot
	snapshotAliases                                                             map[string]string
	deletedSnapshots                                                            map[string]bool
	snapshotCreateRequests                                                      int
	snapshotCreated, snapshotListed, snapshotDeleted, aliasRequests             int
	snapshotCreateStatus, snapshotListStatus, snapshotDeleteStatus, aliasStatus int
	snapshotCreateAmbiguous                                                     bool
	snapshotPending                                                             bool
	snapshotRawIDs                                                              bool
}

type lifecycleSnapshot struct {
	ID, SourceID, Name string
	Ready              bool
	Sandbox            sandboxWire
}

func (f *lifecycleProvider) snapshotResponse(point *lifecycleSnapshot) snapshotWire {
	name := "team/" + point.Name + ":default"
	id := name
	if f.snapshotRawIDs {
		id = point.ID + ":default"
	}
	return snapshotWire{ID: id, Names: []string{name}}
}

func newLifecycleProvider(t *testing.T) *lifecycleProvider {
	t.Helper()
	f := &lifecycleProvider{snapshots: map[string]*lifecycleSnapshot{}, snapshotAliases: map[string]string{}, deletedSnapshots: map[string]bool{}, sandboxes: map[string]*sandboxWire{}, files: map[string][]byte{}, ready: true, capacity: 32 << 30, capacitySeen: make(chan struct{}, 1)}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *lifecycleProvider) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.beforeRequest != nil {
		f.beforeRequest(r)
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/sandboxes" && r.Method == http.MethodPost {
		var request struct {
			TemplateID string            `json:"templateID"`
			Metadata   map[string]string `json:"metadata"`
			EnvVars    map[string]string `json:"envVars"`
			AutoPause  bool              `json:"autoPause"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			w.WriteHeader(400)
			return
		}
		templateID := strings.TrimSuffix(request.TemplateID, ":default")
		if strings.HasPrefix(templateID, "snapshot-") && f.snapshots[templateID] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.createStatus >= 400 && f.createStatus < 500 {
			w.WriteHeader(f.createStatus)
			return
		}
		f.created++
		f.autoPause = request.AutoPause
		id := fmt.Sprintf("guest-%d", f.created)
		s := &sandboxWire{ID: id, TemplateID: request.TemplateID, EnvdVersion: "0.4.6", EnvdAccessToken: "envd-secret", TrafficAccessToken: "traffic-secret", Metadata: request.Metadata, CPUCount: 2, MemoryMB: 3072, State: "running", StartedAt: time.Now().UTC()}
		if point := f.snapshots[templateID]; point != nil {
			s.CPUCount, s.MemoryMB = point.Sandbox.CPUCount, point.Sandbox.MemoryMB
		}
		f.sandboxes[id] = s
		f.env = request.EnvVars
		if f.createStatus != 0 {
			w.WriteHeader(f.createStatus)
			return
		}
		response := *s
		if f.partialCreate {
			response.TrafficAccessToken = ""
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(response)
		return
	}
	if r.URL.Path == "/v2/sandboxes" {
		var all []sandboxWire
		for _, s := range f.sandboxes {
			all = append(all, *s)
		}
		_ = json.NewEncoder(w).Encode(all)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/templates/aliases/") && r.Method == http.MethodGet {
		f.aliasRequests++
		if f.aliasStatus != 0 {
			w.WriteHeader(f.aliasStatus)
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/templates/aliases/"), ":default")
		id := f.snapshotAliases[name]
		if id == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"templateID": id})
		return
	}
	if r.URL.Path == "/snapshots" && r.Method == http.MethodGet {
		f.snapshotListed++
		if f.snapshotListStatus != 0 {
			w.WriteHeader(f.snapshotListStatus)
			return
		}
		query := r.URL.Query()
		if query.Get("limit") != "100" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		all := make([]snapshotWire, 0)
		for _, point := range f.snapshots {
			if !point.Ready || query.Get("sandboxID") != "" && query.Get("sandboxID") != point.SourceID {
				continue
			}
			name := strings.TrimSuffix(query.Get("name"), ":default")
			if name != "" && name != point.ID && name != point.Name && name != "team/"+point.Name {
				continue
			}
			all = append(all, f.snapshotResponse(point))
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		_ = json.NewEncoder(w).Encode(all)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/templates/") && r.Method == http.MethodDelete {
		if f.snapshotDeleteStatus != 0 {
			w.WriteHeader(f.snapshotDeleteStatus)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/templates/")
		point := f.snapshots[id]
		if point == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for _, sandbox := range f.sandboxes {
			if strings.TrimSuffix(sandbox.TemplateID, ":default") == id {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		delete(f.snapshots, id)
		if f.snapshotAliases[point.Name] == id {
			delete(f.snapshotAliases, point.Name)
		}
		if f.snapshotAliases["team/"+point.Name] == id {
			delete(f.snapshotAliases, "team/"+point.Name)
		}
		f.deletedSnapshots[id] = true
		f.snapshotDeleted++
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/sandboxes/") {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/sandboxes/"), "/")
		s := f.sandboxes[parts[0]]
		if len(parts) == 1 && r.Method == http.MethodGet {
			f.getRequests++
			if f.getStatus != 0 {
				w.WriteHeader(f.getStatus)
				return
			}
		}
		if len(parts) == 1 && r.Method == http.MethodDelete && f.deleteStatus != 0 {
			w.WriteHeader(f.deleteStatus)
			return
		}
		if s == nil && len(parts) == 1 && r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if s == nil {
			w.WriteHeader(404)
			return
		}
		if len(parts) == 1 {
			switch r.Method {
			case http.MethodGet:
				response := *s
				response.EnvdAccessToken = ""
				response.TrafficAccessToken = ""
				if f.resourceMismatch {
					response.MemoryMB = 512
				}
				_ = json.NewEncoder(w).Encode(response)
			case http.MethodDelete:
				delete(f.sandboxes, s.ID)
				f.deleted++
				w.WriteHeader(204)
			default:
				w.WriteHeader(405)
			}
			return
		}
		switch parts[1] {
		case "snapshots":
			f.snapshotCreateRequests++
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 || body["memory"] != true {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			name, ok := body["name"].(string)
			if !ok || !providerIDPattern.MatchString(name) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if f.snapshotCreateStatus != 0 && !f.snapshotCreateAmbiguous {
				w.WriteHeader(f.snapshotCreateStatus)
				return
			}
			f.snapshotCreated++
			id := f.snapshotAliases[name]
			if id == "" {
				id = fmt.Sprintf("snapshot-%d", f.snapshotCreated)
			}
			point := &lifecycleSnapshot{ID: id, SourceID: s.ID, Name: name, Ready: !f.snapshotPending, Sandbox: *s}
			f.snapshots[id] = point
			f.snapshotAliases[name], f.snapshotAliases["team/"+name] = id, id
			if f.snapshotCreateStatus != 0 {
				w.WriteHeader(f.snapshotCreateStatus)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(f.snapshotResponse(point))
		case "pause":
			var body map[string]any
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, map[string]any{"memory": true, "requireHealthyGuest": true}) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if f.pauseStatus != 0 {
				w.WriteHeader(f.pauseStatus)
				_, _ = io.WriteString(w, f.pauseErrorBody)
				return
			}
			s.State = "paused"
			f.paused++
			w.WriteHeader(204)
		case "connect":
			if f.connectFailures > 0 {
				f.connectFailures--
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if f.connectStatus != 0 {
				w.WriteHeader(f.connectStatus)
				return
			}
			s.State = "running"
			s.TrafficAccessToken = "resumed-traffic-secret"
			s.EnvdAccessToken = "resumed-envd-secret"
			f.connected++
			_ = json.NewEncoder(w).Encode(s)
		case "timeout":
			var body struct {
				Timeout int `json:"timeout"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			end := time.Now().UTC().Add(time.Duration(body.Timeout) * time.Second)
			if !f.maxEndAt.IsZero() && end.After(f.maxEndAt) {
				end = f.maxEndAt
			}
			s.EndAt = end
			f.renewed++
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
		return
	}
	s := f.sandboxes[r.Header.Get("E2b-Sandbox-Id")]
	if s == nil || r.Header.Get("e2b-traffic-access-token") != s.TrafficAccessToken {
		w.WriteHeader(403)
		return
	}
	if r.URL.Path == "/files" {
		if f.uploadStatus != 0 && r.Method == http.MethodPost {
			w.WriteHeader(f.uploadStatus)
			return
		}
		if r.Header.Get("E2b-Sandbox-Port") != "49983" || r.Header.Get("X-Access-Token") != s.EnvdAccessToken {
			w.WriteHeader(403)
			return
		}
		if r.Method == http.MethodGet {
			f.readBootstrapFile(w, r)
			return
		}
		reader, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(400)
			return
		}
		part, err := reader.NextPart()
		if err != nil {
			w.WriteHeader(400)
			return
		}
		data, err := io.ReadAll(part)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		path := r.URL.Query().Get("path")
		f.files[path] = data
		_ = json.NewEncoder(w).Encode([]map[string]string{{"path": path, "type": "file"}})
		return
	}
	if r.URL.Path == "/process.Process/Start" {
		if f.processStatus != 0 {
			w.WriteHeader(f.processStatus)
			return
		}
		var header [5]byte
		if _, err := io.ReadFull(r.Body, header[:]); err != nil {
			w.WriteHeader(400)
			return
		}
		payload := make([]byte, binary.BigEndian.Uint32(header[1:]))
		if _, err := io.ReadFull(r.Body, payload); err != nil {
			w.WriteHeader(400)
			return
		}
		var body struct {
			Process struct {
				Args []string `json:"args"`
			} `json:"process"`
		}
		if json.Unmarshal(payload, &body) != nil || len(body.Process.Args) != 3 {
			w.WriteHeader(400)
			return
		}
		f.command = body.Process.Args[2]
		w.Header().Set("Content-Type", "application/connect+json")
		_, _ = w.Write(processTestFrame(0, `{"event":{"start":{"pid":321}}}`))
		return
	}
}

func (f *lifecycleProvider) readBootstrapFile(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("path") {
	case bootstrapRoot + "/capacity":
		select {
		case f.capacitySeen <- struct{}{}:
		default:
		}
		if !f.ready {
			w.WriteHeader(404)
			return
		}
		_, _ = fmt.Fprint(w, f.capacity)
	case bootstrapRoot + "/bootstrap.log":
		_, _ = io.WriteString(w, f.logs)
	case runnerFile:
		_, _ = w.Write(f.files[runnerFile])
	default:
		w.WriteHeader(404)
	}
}

// lifecycleOptions bounds Create by a generous boot deadline: a whole Create
// runs under it, and a loaded -race runner can spend seconds before provisioning.

func lifecycleOptions(t *testing.T, f *lifecycleProvider) Options {
	t.Helper()
	return Options{ClientOptions: ClientOptions{APIURL: f.server.URL, SandboxURL: f.server.URL, APIKey: "api-secret"}, OwnerID: "test-owner", Cluster: testJournal(t), Profiles: []TemplateProfile{{Image: "prepared-image", TemplateID: "template-one", CPUCores: 2, MemoryMB: 3072, DiskGi: 20}}, BootTimeout: time.Minute, Lease: time.Hour, RenewInterval: 10 * time.Minute}
}

func lifecycleSpec(id string) driver.Spec {
	return driver.Spec{ID: id, Image: "prepared-image", Resources: driver.Resources{CPUCores: 2, MemoryMB: 3072, DiskGi: 20}, Env: map[string]string{"GRASP_RUNTIME_URL": "http://runtime.invalid/bundle.tgz", "ROOT_PASSWORD": "workspace-password"}, WorkspaceDir: "/root/workspace", Labels: map[string]string{"test": "lifecycle"}}
}

func openLifecycleDriver(t *testing.T, opts Options) *Driver {
	t.Helper()
	s, err := NewUnstarted(opts)
	if err != nil {
		t.Fatal(err)
	}
	d := &Driver{opts: s.opts, client: s.client, entries: map[string]*entry{}, done: make(chan struct{})}
	ids, err := s.ids(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err = d.load(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	if err = d.restoreAllocations(); err != nil {
		cancel()
		t.Fatal(err)
	}
	go d.maintain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Error(err)
		}
	})
	return d
}

func TestDriverLifecyclePrivateStateAndStableRestart(t *testing.T) {
	f := newLifecycleProvider(t)
	opts := lifecycleOptions(t, f)
	d := openLifecycleDriver(t, opts)
	spec := lifecycleSpec("gw-one")
	spec.Config = &driver.ConfigInject{ConfigRoot: "/root/tool-config"}
	spec.Env["SANDBOX_INJECT_HEADERS"] = "Authorization: synthetic-config-secret"
	h, err := d.Create(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name() != "e2b" || h.ID != spec.ID || h.Name != "guest-1" || h.Status != driver.StatusRunning {
		t.Fatalf("incorrect handle: %+v", h)
	}
	f.mu.Lock()
	environment := f.env
	command := f.command
	files := make(map[string][]byte)
	for p, b := range f.files {
		files[p] = b
	}
	f.mu.Unlock()
	if environment["SANDBOX_INJECT_HEADERS"] != "Authorization: synthetic-config-secret" || environment["GRASP_RUNTIME_URL"] != spec.Env["GRASP_RUNTIME_URL"] || environment["CONFIG_ROOT"] != spec.Config.ConfigRoot || environment["WORKSPACE_DIR"] != "/root/workspace" || !strings.Contains(command, "nohup bash") || len(files) != 2 || strings.Contains(command, "workspace-password") {
		t.Fatal("bootstrap environment/credential separation failed")
	}
	var envFile, bootstrap string
	for path, b := range files {
		if strings.HasSuffix(path, "/env.sh") || strings.HasSuffix(path, "-env.sh") {
			envFile = string(b)
		}
		if strings.HasSuffix(path, "/bootstrap.sh") || strings.HasSuffix(path, "-bootstrap.sh") {
			bootstrap = string(b)
		}
	}
	if !strings.Contains(envFile, "workspace-password") || !strings.Contains(bootstrap, "/grasp-bootstrap.sh fetch") || !strings.Contains(bootstrap, "export GRASP_SERVICES_LOG=/run/grasp-e2b/bootstrap.log\n") {
		t.Fatal("exact bootstrap did not receive requested environment")
	}
	if _, err := d.Create(t.Context(), spec); err == nil {
		t.Fatal("duplicate gateway ID created another guest")
	}
	f.mu.Lock()
	f.logs = "prefix\napi-secret envd-secret traffic-secret  workspace-password\nlast"
	f.mu.Unlock()
	logs, err := d.Logs(t.Context(), spec.ID, 2)
	if err != nil || strings.Contains(logs, "secret") || strings.Contains(logs, "workspace-password") || !strings.HasSuffix(logs, "last") {
		t.Fatalf("log redaction/tail: %q, %v", logs, err)
	}
	if err := d.Stop(t.Context(), spec.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.Stop(t.Context(), spec.ID); err != nil {
		t.Fatalf("repeated Stop is not idempotent: %v", err)
	}
	f.mu.Lock()
	pauseCalls := f.paused
	f.mu.Unlock()
	if pauseCalls != 1 {
		t.Fatal("repeated Stop called provider pause twice")
	}
	if status, err := d.Status(t.Context(), spec.ID); err != nil || status != driver.StatusStopped {
		t.Fatalf("paused status %s: %v", status, err)
	}
	f.mu.Lock()
	f.connectFailures = 1
	f.mu.Unlock()
	if err := d.Start(t.Context(), spec.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.Start(t.Context(), spec.ID); err != nil {
		t.Fatalf("running Start is not idempotent: %v", err)
	}
	f.mu.Lock()
	connectCalls := f.connected
	f.mu.Unlock()
	if connectCalls != 1 {
		t.Fatal("running Start called provider Connect")
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if f.deleted != 0 {
		t.Error("gateway Close destroyed provider guest")
	}
	f.mu.Unlock()
	d2 := openLifecycleDriver(t, opts)
	listed, err := d2.List(t.Context())
	if err != nil || len(listed) != 1 {
		t.Fatalf("owned list: %v %v", listed, err)
	}
	d2.sweep(t.Context())
	f.mu.Lock()
	renewed := f.renewed
	f.mu.Unlock()
	if renewed < 1 {
		t.Fatal("running lease was not renewed")
	}
	if err := d2.Destroy(t.Context(), spec.ID); err != nil {
		t.Fatal(err)
	}
	if err := d2.Destroy(t.Context(), spec.ID); err != nil {
		t.Fatal("destroy is not idempotent")
	}
	if err := d2.journalExists(t.Context(), spec.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("destroy retained private record")
	}
	if status, err := d2.Status(t.Context(), spec.ID); err != nil || status != driver.StatusNotFound {
		t.Fatalf("destroyed status %s: %v", status, err)
	}
}

func TestDriverRejectsUnsupportedInputsBeforeProviderCreate(t *testing.T) {
	f := newLifecycleProvider(t)
	d := openLifecycleDriver(t, lifecycleOptions(t, f))
	for name, mutate := range map[string]func(*driver.Spec){
		"invalid-id": func(s *driver.Spec) { s.ID = "../bad" }, "image": func(s *driver.Spec) { s.Image = "other" }, "cpu": func(s *driver.Spec) { s.Resources.CPUCores = 1 }, "memory": func(s *driver.Spec) { s.Resources.MemoryMB = 4096 }, "disk": func(s *driver.Spec) { s.Resources.DiskGi = 19 },
		"mount": func(s *driver.Spec) { s.Mounts = []string{"/host:/guest"} }, "config-path": func(s *driver.Spec) { s.Config = &driver.ConfigInject{HostPath: "/host"} }, "runtime": func(s *driver.Spec) { delete(s.Env, "GRASP_RUNTIME_URL") }, "env-key": func(s *driver.Spec) { s.Env["bad-key"] = "x" }, "env-nul": func(s *driver.Spec) { s.Env["KEY"] = "bad\x00value" },
	} {
		t.Run(name, func(t *testing.T) {
			spec := lifecycleSpec("invalid")
			mutate(&spec)
			if _, err := d.Create(t.Context(), spec); err == nil {
				t.Fatal("unsupported input accepted")
			}
		})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.created != 0 {
		t.Fatal("invalid input reached provider")
	}
}

func TestDriverCreateFailureRetiresOnlyOwnedGuests(t *testing.T) {
	for _, test := range []struct {
		name      string
		configure func(*lifecycleProvider)
	}{
		{"ambiguous-create", func(f *lifecycleProvider) { f.createStatus = 500 }},
		{"missing-private-token", func(f *lifecycleProvider) { f.partialCreate = true }},
		{"wrong-resources", func(f *lifecycleProvider) { f.resourceMismatch = true }},
		{"upload", func(f *lifecycleProvider) { f.uploadStatus = 500 }},
		{"process", func(f *lifecycleProvider) { f.processStatus = 500 }},
		{"disk-capacity", func(f *lifecycleProvider) { f.capacity = 19 << 30 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newLifecycleProvider(t)
			test.configure(f)
			f.sandboxes["foreign"] = &sandboxWire{ID: "foreign", Metadata: map[string]string{ownerLabel: "other", idLabel: "gw-fail", driverLabel: "e2b"}}
			d := openLifecycleDriver(t, lifecycleOptions(t, f))
			if _, err := d.Create(t.Context(), lifecycleSpec("gw-fail")); err == nil {
				t.Fatal("failed provisioning succeeded")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.sandboxes) != 1 || f.sandboxes["foreign"] == nil || f.deleted != 1 {
				t.Fatalf("owned failure cleanup wrong: count%d deleted%d", len(f.sandboxes), f.deleted)
			}
		})
	}
}

func TestDriverCancelCreateAndCleanupRetry(t *testing.T) {
	f := newLifecycleProvider(t)
	f.ready = false
	opts := lifecycleOptions(t, f)
	opts.BootTimeout = 5 * time.Second
	d := openLifecycleDriver(t, opts)
	created := make(chan error, 1)
	go func() { _, err := d.Create(context.Background(), lifecycleSpec("cancelled")); created <- err }()
	select {
	case <-f.capacitySeen:
	case <-time.After(2 * time.Second):
		t.Fatal("bootstrap did not reach capacity check")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := d.Destroy(ctx, "cancelled"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-created:
		if err == nil {
			t.Fatal("cancelled create succeeded")
		}
	case <-ctx.Done():
		t.Fatal("Destroy could not cancel blocked bootstrap")
	}
	f.mu.Lock()
	f.ready = true
	f.mu.Unlock()
	if _, err := d.Create(t.Context(), lifecycleSpec("retry")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.deleteStatus = 503
	f.mu.Unlock()
	if err := d.Destroy(t.Context(), "retry"); err == nil {
		t.Fatal("provider delete failure was hidden")
	}
	if err := d.journalExists(t.Context(), "retry"); err != nil {
		t.Fatal("failed delete lost recovery record")
	}
	if status, err := d.Status(t.Context(), "retry"); err != nil || status != driver.StatusRunning {
		t.Fatal("failed deletion hid the still allocated provider workload")
	}
	if err := d.Stop(t.Context(), "retry"); !errors.Is(err, ErrNotFound) {
		t.Fatal("deleting guest accepted pause")
	}
	f.mu.Lock()
	f.deleteStatus = 0
	f.mu.Unlock()
	d.sweep(t.Context())
	if _, err := d.lookup("retry"); !errors.Is(err, ErrNotFound) {
		t.Fatal("renewal sweep did not retry owned deletion")
	}
}

func TestDriverOwnershipExpiryAndStoppedRestart(t *testing.T) {
	f := newLifecycleProvider(t)
	opts := lifecycleOptions(t, f)
	d := openLifecycleDriver(t, opts)
	if _, err := d.Create(t.Context(), lifecycleSpec("owned")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.sandboxes["guest-1"].Metadata[ownerLabel] = "foreign"
	f.mu.Unlock()
	if _, err := d.Get(t.Context(), "owned"); err == nil {
		t.Fatal("Get trusted foreign ownership")
	}
	if err := d.Destroy(t.Context(), "owned"); err == nil {
		t.Fatal("Destroy deleted foreign guest")
	}
	f.mu.Lock()
	if f.deleted != 0 {
		t.Error("foreign provider deleted")
	}
	f.sandboxes["guest-1"].Metadata[ownerLabel] = opts.OwnerID
	f.mu.Unlock()
	if err := d.Destroy(t.Context(), "owned"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Create(t.Context(), lifecycleSpec("paused")); err != nil {
		t.Fatal(err)
	}
	if err := d.Stop(t.Context(), "paused"); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2 := openLifecycleDriver(t, opts)
	f.mu.Lock()
	connected := f.connected
	beforeRenewed := f.renewed
	f.mu.Unlock()
	if connected != 0 {
		t.Fatal("gateway restart implicitly resumed a paused guest")
	}
	d2.sweep(t.Context())
	f.mu.Lock()
	renewed := f.renewed
	f.mu.Unlock()
	if renewed != beforeRenewed {
		t.Fatal("paused guest lease was renewed")
	}
	if err := d2.Start(t.Context(), "paused"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	delete(f.sandboxes, "guest-2")
	f.mu.Unlock()
	if status, err := d2.Status(t.Context(), "paused"); err != nil || status != driver.StatusNotFound {
		t.Fatalf("expired provider status: %s %v", status, err)
	}
	listed, err := d2.List(t.Context())
	if err != nil || len(listed) != 0 {
		t.Fatal("expired guest remained listed")
	}
	if err := d2.Destroy(t.Context(), "paused"); err != nil {
		t.Fatal(err)
	}
}

func TestDriverReinstallAndErrorResponses(t *testing.T) {
	f := newLifecycleProvider(t)
	d := openLifecycleDriver(t, lifecycleOptions(t, f))
	spec := lifecycleSpec("reinstall")
	if _, err := d.Create(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if err := d.Reinstall(t.Context(), spec, true); err == nil {
		t.Fatal("data-preserving reinstall silently discarded data")
	}
	missing := spec
	missing.Env = nil
	if err := d.Reinstall(t.Context(), missing, false); err == nil {
		t.Fatal("reinstall accepted a missing runtime")
	}
	if state, err := d.Status(t.Context(), spec.ID); err != nil || state != driver.StatusRunning {
		t.Fatal("reinstall destroyed the original guest", state, err)
	}
	invalid := spec
	invalid.Resources.MemoryMB = 512
	if err := d.Reinstall(t.Context(), invalid, false); err == nil {
		t.Fatal("unsupported profile accepted")
	}
	if err := d.Reinstall(t.Context(), spec, false); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	count := f.created
	f.getStatus = 503
	f.mu.Unlock()
	if count != 2 {
		t.Fatal("reinstall did not replace provider guest")
	}
	if status, err := d.Status(t.Context(), spec.ID); err == nil || status != driver.StatusError {
		t.Fatal("provider status error hidden")
	}
	if _, err := d.List(t.Context()); err == nil {
		t.Fatal("provider list error hidden")
	}
	f.mu.Lock()
	f.getStatus = 0
	f.pauseStatus = 503
	f.mu.Unlock()
	if err := d.Stop(t.Context(), spec.ID); err == nil {
		t.Fatal("pause error hidden")
	}
	f.mu.Lock()
	f.pauseStatus = 0
	f.mu.Unlock()
	if err := d.Stop(t.Context(), spec.ID); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.connectStatus = 503
	f.mu.Unlock()
	if err := d.Start(t.Context(), spec.ID); err == nil {
		t.Fatal("connect error hidden")
	}
	for _, operation := range []func() error{func() error { return d.Stop(t.Context(), "missing") }, func() error { return d.Start(t.Context(), "missing") }} {
		if !errors.Is(operation(), ErrNotFound) {
			t.Fatal("unknown guest lookup did not fail closed")
		}
	}
	if _, err := d.Logs(t.Context(), "missing", 0); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown guest logs did not fail closed")
	}
}

func TestDriverOptionValidationAndShellEnvironment(t *testing.T) {
	f := newLifecycleProvider(t)
	for _, change := range []func(*Options){func(o *Options) { o.OwnerID = "" }, func(o *Options) { o.Cluster = nil }, func(o *Options) { o.Profiles = nil }, func(o *Options) { o.Profiles[0].CPUCores = .5 }, func(o *Options) { o.Profiles[0].CPUCores = math.NaN() }, func(o *Options) { o.Profiles[0].CPUCores = math.Inf(1) }, func(o *Options) { o.Profiles[0].MemoryMB = 0 }, func(o *Options) { o.Profiles[0].DiskGi = 0 }, func(o *Options) { o.Profiles = append(o.Profiles, o.Profiles[0]) }, func(o *Options) { o.Lease = 10 * time.Second }, func(o *Options) { o.RenewInterval = o.Lease / 2 }, func(o *Options) { o.APIURL = "file:///bad" }, func(o *Options) { o.SandboxURL = "http://host/path" }} {
		opts := lifecycleOptions(t, f)
		change(&opts)
		if d, err := New(opts); err == nil {
			_ = d.Close()
			t.Fatal("invalid driver options accepted")
		}
	}
	text, err := shellEnvironment(map[string]string{"Z": "a'b", "_A2": "$(untouched)\nline"})
	if err != nil || text != "export Z='a'\"'\"'b'\nexport _A2='$(untouched)\nline'\n" {
		t.Fatalf("environment quoting/order: %q %v", text, err)
	}
	for _, key := range []string{"", "2BAD", "A-B", "ä"} {
		if validEnvKey(key) {
			t.Fatalf("invalid environment key accepted: %q", key)
		}
	}
	if _, err := shellEnvironment(map[string]string{"SAFE": "\x00"}); err == nil {
		t.Fatal("NUL environment accepted")
	}
	for _, ref := range []string{"template-one", "team/template:v1", "team/stable.alias"} {
		if !validTemplateRef(ref) {
			t.Fatalf("official template reference rejected: %s", ref)
		}
	}
	for _, ref := range []string{"", "bad ref", "bad?token", strings.Repeat("a", 257)} {
		if validTemplateRef(ref) {
			t.Fatal("invalid template reference accepted")
		}
	}
}

func TestDriverConfirmsPendingNativePauseAfterRestart(t *testing.T) {
	f := newLifecycleProvider(t)
	opts := lifecycleOptions(t, f)
	d := openLifecycleDriver(t, opts)
	const id = "slow-pause"
	if _, err := d.Create(t.Context(), lifecycleSpec(id)); err != nil {
		t.Fatal(err)
	}

	f.mu.Lock()
	f.pauseStatus = http.StatusServiceUnavailable
	f.pauseErrorBody = `{"error_code":"pause_pending"}`
	f.mu.Unlock()
	if err := d.Stop(t.Context(), id); !errors.Is(err, driver.ErrPausePending) {
		t.Fatalf("initial pause: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	f.mu.Lock()
	f.sandboxes["guest-1"].State = "paused" // GET can say paused before the save finishes.
	f.mu.Unlock()
	d = openLifecycleDriver(t, opts)
	if err := d.Stop(t.Context(), id); !errors.Is(err, driver.ErrPausePending) {
		t.Fatalf("accepted pending pause reported as saved after restart: %v", err)
	}

	f.mu.Lock()
	f.pauseStatus = http.StatusConflict
	f.pauseErrorBody = `{"message":"pause options conflict"}`
	f.mu.Unlock()
	if err := d.Stop(t.Context(), id); err == nil {
		t.Fatal("an unrelated conflict confirmed the pause")
	}
	f.mu.Lock()
	f.pauseErrorBody = `{"message":"Error pausing sandbox - sandbox 'guest-1' is already paused"}`
	f.mu.Unlock()
	if err := d.Stop(t.Context(), id); err != nil {
		t.Fatalf("completed pause was not accepted: %v", err)
	}
	if err := d.Start(t.Context(), id); err != nil {
		t.Fatalf("resume of saved sandbox: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.created != 1 || f.deleted != 0 || f.connected != 1 {
		t.Fatalf("resume changed identity: created=%d deleted=%d connected=%d", f.created, f.deleted, f.connected)
	}
}

func TestDriverPauseAndResumeCrashWindowsRecover(t *testing.T) {
	f := newLifecycleProvider(t)
	opts := lifecycleOptions(t, f)
	d := openLifecycleDriver(t, opts)
	if _, err := d.Create(t.Context(), lifecycleSpec("crash-window")); err != nil {
		t.Fatal(err)
	}
	// Provider pause succeeded, but the gateway stopped before persisting its
	// phase. Restoration must adopt the stopped state without auto-resuming.
	f.mu.Lock()
	f.sandboxes["guest-1"].State = "paused"
	f.mu.Unlock()
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2 := openLifecycleDriver(t, opts)
	if err := d2.Start(t.Context(), "crash-window"); err != nil {
		t.Fatalf("provider-paused durable-running guest cannot be resumed: %v", err)
	}
	if err := d2.Stop(t.Context(), "crash-window"); err != nil {
		t.Fatal(err)
	}
	// Conversely, a provider resume can succeed just before the phase commit.
	// Fresh credentials are already persisted; Get should recover. Existing
	// guests may have consumed storage since creation, so capacity is not reset.
	f.mu.Lock()
	f.sandboxes["guest-1"].State = "running"
	f.capacity = 0
	f.mu.Unlock()
	if h, err := d2.Get(t.Context(), "crash-window"); err != nil || h.Status != driver.StatusRunning {
		t.Fatalf("uncertain resume did not recover: %v", err)
	}
	e, _ := d2.lookup("crash-window")
	e.mu.Lock()
	phase := e.record.Phase
	e.mu.Unlock()
	if phase != "running" {
		t.Fatal("recovered running phase was not committed")
	}
	if err := d2.Close(); err != nil {
		t.Fatal(err)
	}
	d3 := openLifecycleDriver(t, opts)
	if err := d3.Destroy(t.Context(), "crash-window"); err != nil {
		t.Fatal(err)
	}
}

func TestDriverDefaultsLockAndPeriodicLeaseRenewal(t *testing.T) {
	f := newLifecycleProvider(t)
	opts := lifecycleOptions(t, f)
	opts.BootTimeout = 0
	opts.Lease = 0
	opts.RenewInterval = 0
	d := openLifecycleDriver(t, opts)
	if d.opts.BootTimeout <= 0 || d.opts.Lease != time.Hour || d.opts.RenewInterval != time.Hour/3 {
		t.Fatal("driver defaults are invalid")
	}
	peer, err := New(opts)
	if err != nil {
		t.Fatalf("second replica rejected: %v", err)
	}
	if err := peer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	opts.RenewInterval = 5 * time.Millisecond
	d2 := openLifecycleDriver(t, opts)
	if _, err := d2.Create(t.Context(), lifecycleSpec("renewal")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		f.mu.Lock()
		count := f.renewed
		f.mu.Unlock()
		if count >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("periodic lease renewal did not run")
		}
		time.Sleep(time.Millisecond)
	}
	if err := d2.Destroy(t.Context(), "renewal"); err != nil {
		t.Fatal(err)
	}
}

func TestDriverReadAndMutationFailuresDoNotChangeOwnership(t *testing.T) {
	f := newLifecycleProvider(t)
	d := openLifecycleDriver(t, lifecycleOptions(t, f))
	if _, err := d.Create(t.Context(), lifecycleSpec("access")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Status(t.Context(), "access"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	before := f.getRequests
	f.getStatus = 503
	f.mu.Unlock()
	if status, err := d.Status(t.Context(), "access"); err != nil || status != driver.StatusRunning {
		t.Fatal("short status cache did not preserve successful probe")
	}
	f.mu.Lock()
	after := f.getRequests
	f.mu.Unlock()
	if after != before {
		t.Fatal("cached status still queried provider")
	}
	e, _ := d.lookup("access")
	e.mu.Lock()
	e.statusAt = time.Now().Add(-3 * time.Second)
	e.mu.Unlock()
	if _, err := d.Status(t.Context(), "access"); err == nil {
		t.Fatal("expired status cache hid provider error")
	}
	if err := d.Stop(t.Context(), "access"); err == nil {
		t.Fatal("provider Get failure did not block mutation")
	}
	if _, err := d.Logs(t.Context(), "access", 0); err == nil {
		t.Fatal("provider Get failure did not block logs")
	}
	f.mu.Lock()
	f.getStatus = 0
	f.mu.Unlock()
	if _, err := d.Logs(t.Context(), "access", 0); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.sandboxes["guest-1"].Metadata[ownerLabel] = "another-owner"
	f.mu.Unlock()
	if err := d.Stop(t.Context(), "access"); err == nil {
		t.Fatal("pause mutated foreign provider guest")
	}
	if _, err := d.Logs(t.Context(), "access", 0); err == nil {
		t.Fatal("logs accessed foreign provider guest")
	}
	e.mu.Lock()
	e.record.Phase = "paused"
	e.mu.Unlock()
	if err := d.Start(t.Context(), "access"); err == nil {
		t.Fatal("resume mutated foreign provider guest")
	}
	f.mu.Lock()
	f.sandboxes["guest-1"].Metadata[ownerLabel] = d.opts.OwnerID
	f.mu.Unlock()
	if err := d.Destroy(t.Context(), "access"); err != nil {
		t.Fatal(err)
	}
}

func TestDriverRunningStartNeverImplicitlyResumesUnexpectedPause(t *testing.T) {
	f := newLifecycleProvider(t)
	d := openLifecycleDriver(t, lifecycleOptions(t, f))
	if _, err := d.Create(t.Context(), lifecycleSpec("explicit-start")); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.getStatus = 503
	f.mu.Unlock()
	if err := d.Start(t.Context(), "explicit-start"); err == nil {
		t.Fatal("idempotent Start hid an unhealthy provider")
	}
	f.mu.Lock()
	f.getStatus = 0
	f.sandboxes["guest-1"].State = "paused"
	f.mu.Unlock()
	if err := d.Start(t.Context(), "explicit-start"); err == nil {
		t.Fatal("running-phase Start accepted an unexpected provider pause")
	}
	f.mu.Lock()
	connected := f.connected
	f.mu.Unlock()
	if connected != 0 {
		t.Fatal("read-only running-phase check resumed the guest")
	}
	if err := d.Start(t.Context(), "explicit-start"); err != nil {
		t.Fatal("explicit retry could not resume the now-known paused guest")
	}
	e, _ := d.lookup("explicit-start")
	e.mu.Lock()
	e.record.Phase = "creating"
	e.mu.Unlock()
	if err := d.Start(t.Context(), "explicit-start"); err == nil {
		t.Fatal("incomplete guest accepted Start")
	}
	if err := d.Destroy(t.Context(), "explicit-start"); err != nil {
		t.Fatal(err)
	}
}
