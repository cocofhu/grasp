package resident

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

func pauseRuntime(t *testing.T) *gateway.RuntimeBundle {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.tgz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"MANIFEST": "version=" + strings.Repeat("a", 64) + "\narch=amd64\nmin_image=4\n", "scripts/grasp-bootstrap.sh": "#!/bin/bash\nexit 0\n"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0700, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, closeWriter := range []func() error{tw.Close, gz.Close, file.Close} {
		if err := closeWriter(); err != nil {
			t.Fatal(err)
		}
	}
	return gateway.NewRuntimeBundle(path)
}

func TestWakeProviderPauseAfterCompletedFileRestore(t *testing.T) {
	f := newStopFixture(t)
	f.sbx.mgr = gateway.NewManager(f.fg.Client(), gateway.ManagerOptions{
		InstallationID: sandboxtest.InstallationID, Executor: f.fg.Commands.Run,
		WorkspaceDir: "/root/workspace", InjectStore: sandboxrecords.NewBundles(f.db, databasetest.S3Bucket(t)),
		Runtime: pauseRuntime(t),
	})
	starts := make(chan gateway.GWStartOptions, 3)
	f.fg.OnStart = func(opts gateway.GWStartOptions) { starts <- opts }
	f.stop(t)
	f.resume(t)
	if len(starts) != 1 {
		t.Fatal("expected one cold start")
	}
	cold := <-starts
	if cold.Bootstrap == nil || len(cold.Bootstrap.Files) < 2 || cold.Bootstrap.Files[0].Role != "git" || cold.RestoreEnv == nil {
		t.Fatal("release missed the full batch")
	}
	row := f.recovery(t)
	if len(row.RecoveryPoints) != 1 {
		t.Fatal("lost historical archive")
	}
	f.fg.SetStatus(row.Name, "stopped")
	f.resume(t)
	if len(starts) != 1 {
		t.Fatal("expected one warm start")
	}
	warm := <-starts
	if warm.Bootstrap == nil || len(warm.Bootstrap.Files) != 1 || warm.Bootstrap.Files[0].Role != "runtime" || warm.RestoreEnv != nil || warm.BootstrapScript == "" {
		t.Fatal("historical recovery point treated as current release")
	}
	if len(starts) != 0 || len(f.exec.restoredArchives()) != 1 {
		t.Fatal("repeated start or replaced retained edits")
	}
}
