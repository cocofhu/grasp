package resident

import (
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// The fixture remembers one receipt across independent connections just as
// the Runner does. The request log lets the test check what crossed the link.
func runServiceFixture(t *testing.T, f *stopFixture) <-chan link.ManagedRequest {
	t.Helper()
	return runServiceFixtureModes(t, f, true)
}

func runServiceFixtureModes(t *testing.T, f *stopFixture, supportsModes bool) <-chan link.ManagedRequest {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.fg.RuntimeBinding = "runner"
	f.fg.ServeManaged(f.recovery(t).Name, ln.Addr().String())
	requests := make(chan link.ManagedRequest, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		state := link.ManagedResult{Epoch: "epoch", SupportsModes: supportsModes}
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			var q link.ManagedRequest
			if err := json.NewDecoder(conn).Decode(&q); err != nil {
				t.Error(err)
				_ = conn.Close()
				return
			}
			select {
			case requests <- q:
			default:
				t.Error("unexpected number of Runner requests")
			}
			switch {
			case q.Start:
				state.RunID, state.Running, state.Ready = q.RunID, true, true
			case q.Stop:
				state.Running, state.Ready, state.Exited = false, false, true
			}
			reply := state
			if q.Logs {
				reply.Log, reply.Next = "ready", q.Cursor+5
			}
			if err := json.NewEncoder(conn).Encode(reply); err != nil {
				t.Error(err)
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	return requests
}

func TestProjectServiceRunnerReceipts(t *testing.T) {
	f := newStopFixture(t)
	s := f.sbx
	ctx := t.Context()
	requests := runServiceFixture(t, f)
	resolve := func(string, string) (string, error) { return "web", nil }
	in := sandboxapi.ServiceInput{Service: sandboxapi.ProjectService{Name: "web", Command: "serve", Port: 3000, HealthPath: "/ready", Directory: ".", SpaceID: "root"}}
	call := func(action sandboxapi.ServiceAction) sandboxapi.ServiceReply {
		t.Helper()
		in.Action = action
		r, err := s.ProjectService(ctx, "alice", "project", in, resolve)
		if err != nil || r.Unknown {
			t.Fatalf("%s: %+v %v", action, r, err)
		}
		in.Service = r.Service
		return r
	}
	call(sandboxapi.ServiceSave)
	first := call(sandboxapi.ServiceStart)
	id := first.Service.RunID
	if id == "" || !first.Available || !first.Running || !first.Ready || first.Service.RunVersion != first.Service.Revision {
		t.Fatal(first)
	}
	for _, action := range []sandboxapi.ServiceAction{sandboxapi.ServiceStart, sandboxapi.ServiceSave, sandboxapi.ServiceRemove} {
		in.Action = action
		if _, err := s.ProjectService(ctx, "alice", "project", in, resolve); !errors.Is(err, sandboxrecords.ErrServiceChanged) {
			t.Fatalf("allowed %s on a live process: %v", action, err)
		}
	}
	in.Cursor = 15
	if logs := call(sandboxapi.ServiceLogs); logs.Log != "ready" || logs.Next != 20 || !logs.Running {
		t.Fatal(logs)
	}
	if stopped := call(sandboxapi.ServiceStop); stopped.Running || stopped.Ready || stopped.Service.RunID != id {
		t.Fatal(stopped)
	}
	if status := call(sandboxapi.ServiceStatus); status.Running || status.Failed {
		t.Fatal(status)
	}
	call(sandboxapi.ServiceRemove)
	if err := s.CheckServiceDependencies(ctx, "project", []string{"root"}); err != nil {
		t.Fatal(err)
	}
	assertServiceDispatch(t, requests, first.Service)
}

func assertServiceDispatch(t *testing.T, requests <-chan link.ManagedRequest, service sandboxapi.ProjectService) {
	t.Helper()
	var starts, stops int
	for len(requests) > 0 {
		q := <-requests
		if !q.Start && !q.Stop {
			continue
		}
		if q.RunID != service.RunID || q.Epoch != "epoch" || q.Revision != service.RunVersion {
			t.Fatalf("incorrect process receipt: %+v", q)
		}
		if q.Stop {
			stops++
			continue
		}
		starts++
		if q.Repository != "web" || q.Command != "serve" || q.HealthPath != "/ready" {
			t.Fatal(q)
		}
	}
	if starts != 1 || stops != 1 {
		t.Fatalf("dispatch counts: %d starts, %d stops", starts, stops)
	}
}

func TestProjectServiceMemberRunsApprovedDefinition(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	requests := runServiceFixture(t, f)
	f.sbx.env = map[string]string{"NODE_ENV": "production", "APP_ENV": "nonstandard", "SECRET": "hidden"}
	resolve := func(space, repo string) (string, error) {
		if space != "root" || repo != "source" {
			t.Fatalf("unexpected checkout %q %q", space, repo)
		}
		return "web", nil
	}
	in := sandboxapi.ServiceInput{Action: sandboxapi.ServiceSave, Service: sandboxapi.ProjectService{
		Name: "app", Command: "serve", Port: 3000, Directory: ".", SpaceID: "root", RepositoryID: "source",
		Shared: true, EnvironmentRef: sandboxapi.SandboxModeEnvironment,
	}}
	saved, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve)
	if err != nil {
		t.Fatal(err)
	}
	in.Actor = "developer"
	in.Service = saved.Service
	in.Service.Command, in.Service.Port, in.Service.Directory = "other", 4000, "other"
	in.Service.EnvironmentRef, in.Service.Shared = "untrusted", false
	in.Service.SpaceID, in.Service.RepositoryID = "other", "other"
	for _, action := range []sandboxapi.ServiceAction{sandboxapi.ServiceSave, sandboxapi.ServiceRemove} {
		in.Action = action
		if _, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve); !errors.Is(err, sandboxrecords.ErrServiceChanged) {
			t.Fatalf("member changed definition via %s: %v", action, err)
		}
	}
	in.Action = sandboxapi.ServiceStart
	started, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve)
	if err != nil || !started.Running {
		t.Fatalf("did not start approved revision: %v %+v", err, started)
	}
	for {
		select {
		case req := <-requests:
			if !req.Start {
				continue
			}
			if req.Command != "serve" || req.Port != 3000 || req.Directory != "." || req.Repository != "web" || len(req.Modes) != 1 || req.Modes["NODE_ENV"] != "production" {
				t.Fatalf("unexpected start request %+v", req)
			}
		default:
			t.Fatal("no start request")
		}
		break
	}
	var row sandboxschema.SandboxProjectService
	if err := f.sbx.db.First(&row, "id = ?", saved.Service.ID).Error; err != nil || row.Actor != in.Actor {
		t.Fatalf("run receipt attributed to %q instead of %q: %v", row.Actor, in.Actor, err)
	}
}

func TestProjectServiceModesRequireSupportAndConfiguration(t *testing.T) {
	for _, supported := range []bool{false, true} {
		f := newStopFixture(t)
		ctx := t.Context()
		requests := runServiceFixtureModes(t, f, supported)
		if !supported {
			f.sbx.env = map[string]string{"APP_ENV": "development"}
		}
		resolve := func(string, string) (string, error) { return "web", nil }
		in := sandboxapi.ServiceInput{Action: sandboxapi.ServiceSave, Service: sandboxapi.ProjectService{
			Name: "web", Directory: ".", Command: "serve", EnvironmentRef: "not-a-profile",
		}}
		if _, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve); !errors.Is(err, sandboxrecords.ErrServiceChanged) {
			t.Fatal("accepted an unknown environment reference", err)
		}
		in.Service.EnvironmentRef = sandboxapi.SandboxModeEnvironment
		saved, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve)
		if err != nil {
			t.Fatal(err)
		}
		in.Service, in.Action = saved.Service, sandboxapi.ServiceStatus
		status, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve)
		if err != nil || !status.ModesUnavailable {
			t.Fatalf("missing warning for unavailable modes: %+v %v", status, err)
		}
		in.Action = sandboxapi.ServiceStart
		if _, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve); !errors.Is(err, sandboxrecords.ErrServiceChanged) {
			t.Fatal("launched with unsupported configuration", err)
		}
		for len(requests) > 0 {
			if (<-requests).Start {
				t.Fatal("start crossed the link")
			}
		}
	}
}

func TestProjectServiceDoesNotPublishOldLogs(t *testing.T) {
	f := newStopFixture(t)
	ctx := t.Context()
	runServiceFixture(t, f)
	resolve := func(string, string) (string, error) { return "web", nil }
	in := sandboxapi.ServiceInput{Service: sandboxapi.ProjectService{Name: "web", Directory: ".", Command: "serve"}}
	call := func(action sandboxapi.ServiceAction) sandboxapi.ServiceReply {
		t.Helper()
		in.Action = action
		r, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve)
		if err != nil || r.Unknown {
			t.Fatalf("%s: %+v %v", action, r, err)
		}
		in.Service = r.Service
		return r
	}
	call(sandboxapi.ServiceSave)
	first := call(sandboxapi.ServiceStart)
	call(sandboxapi.ServiceStop)
	in.Service.Shared = true
	call(sandboxapi.ServiceSave)
	in.Actor, in.Action = "developer", sandboxapi.ServiceLogs
	if _, err := f.sbx.ProjectService(ctx, "alice", "project", in, resolve); !errors.Is(err, sandboxapi.ErrServiceNotShared) {
		t.Fatal("pre-publication logs were exposed", err)
	}
	call(sandboxapi.ServiceStart)
	in.LogRunID = first.Service.RunID
	if got := call(sandboxapi.ServiceLogs); !got.Gap || got.Log != "" {
		t.Fatal("legacy Runner returned a different run as historical output", got)
	}
}
