package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func resumeBundleReplicas(t *testing.T, id string) (*bundleFixture, *bundleFixture) {
	t.Helper()
	pg, root := databasetest.Postgres(t), t.TempDir()
	cfg := databasetest.S3Server(t)
	open := func() *bundleFixture {
		db, err := databasetest.OpenWithFiles(pg, root)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = database.Close(db) })
		bucket, err := objectstore.NewS3(cfg, 0)
		if err != nil {
			t.Fatal(err)
		}
		return &bundleFixture{sandboxrecords.NewBundles(db, bucket), db}
	}
	a, b := open(), open()
	if err := a.db.Create(&sandboxschema.Sandbox{Name: id, ProjectID: "project", ProjectOwner: "owner", Token: "allocation"}).Error; err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestResumeBundleHandoff(t *testing.T) {
	for _, tc := range []struct {
		name            string
		cold, loseReply bool
	}{
		{"ordinary/acknowledged", false, false},
		{"ordinary/lost_reply", false, true},
		{"cold/acknowledged", true, false},
		{"cold/lost_reply", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkResumeHandoff(t, tc.cold, tc.loseReply)
		})
	}
}

func captureResumeStart(t *testing.T, loseReply bool) (string, <-chan GWStartOptions) {
	t.Helper()
	accepted := make(chan GWStartOptions, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/sandboxes/saved":
			sb := GWSandbox{ID: "saved", Status: "stopped", WorkspaceDir: "/workspace", EnvKeys: []string{"SANDBOX_INJECT"}}
			if len(accepted) > 0 {
				sb.Status = "running"
				sb.Endpoints = map[string]string{"session": "127.0.0.1:8765"}
			}
			_ = json.NewEncoder(w).Encode(sb)
		case "POST /api/v1/sandboxes/saved/start":
			var opts GWStartOptions
			if err := json.NewDecoder(r.Body).Decode(&opts); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			select {
			case accepted <- opts:
			default:
				t.Error("repeated start after handoff")
			}
			if loseReply {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL, accepted
}

func checkResumeHandoff(t *testing.T, cold, loseReply bool) {
	id := localID("saved")
	a, b := resumeBundleReplicas(t, id)
	url, accepted := captureResumeStart(t, loseReply)
	path := filepath.Join(t.TempDir(), "runtime.tgz")
	want := writeRuntime(t, path, testVersion('a'), 1)
	mgr := NewManager(fixturePoolClient(url, ""), ManagerOptions{
		ResourceOwner: testResourceOwner, Runtime: NewRuntimeBundle(path), CreateTimeout: time.Second,
		InjectStore: a,
	})
	var err error
	if cold {
		_, err = mgr.ResumePrepared(t.Context(), id, coldResumeSpec(t))
	} else {
		_, err = mgr.Resume(t.Context(), id)
	}
	if (err != nil) != loseReply || len(accepted) != 1 {
		t.Fatalf("starts=%d loseReply=%v err=%v", len(accepted), loseReply, err)
	}
	opts := <-accepted
	// A later publication must not replace the bytes already handed to the guest.
	if _, err := b.Publish(t.Context(), id, time.Minute, []byte("newer version")); err != nil {
		t.Fatal(err)
	}
	if cold {
		if refs := checkResumeBundles(t, b, opts, want); len(refs) != 3 {
			t.Fatalf("cold start received %d inputs, want Git, config and runtime", len(refs))
		}
		return
	}
	if opts.Bootstrap == nil || len(opts.Bootstrap.Files) != 1 || opts.Bootstrap.Files[0].Role != "runtime" {
		t.Fatal("expected runtime only")
	}
	got, err := b.Read(t.Context(), opts.Bootstrap.Grant+"."+opts.Bootstrap.Files[0].Digest, opts.Bootstrap.Token)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("peer read %d runtime bytes, want %d, err %v", len(got), len(want), err)
	}
}
