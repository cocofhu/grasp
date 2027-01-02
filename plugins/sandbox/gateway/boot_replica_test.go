package gateway

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func bootStore(t *testing.T, dsn, endpoint string) sandboxrecords.Bundles {
	t.Helper()
	db, err := databasetest.OpenSchema(config.DatabaseConfig{Driver: config.DatabaseDriverPostgres, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if os.Getenv("TEST_BOOT_PUBLISH") != "" {
		row := sandboxschema.Sandbox{Name: "guest", ProjectID: "test", ProjectOwner: "owner", Token: "allocation"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	bucket, err := objectstore.NewS3(databasetest.S3Config(endpoint), 0)
	if err != nil {
		t.Fatal(err)
	}
	return sandboxrecords.NewBundles(db, bucket)
}

func publishFixture(t *testing.T, dir string) {
	t.Helper()
	pub := inputPublisher{store: bootStore(t, os.Getenv("TEST_BOOT_DSN"), os.Getenv("TEST_BOOT_OBJECTS"))}
	runtime, err := os.ReadFile(filepath.Join(dir, "runtime.tgz"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	for _, version := range []string{"original", "newer"} {
		if err := os.WriteFile(filepath.Join(home, "config"), []byte(version), 0o600); err != nil {
			t.Fatal(err)
		}
		batch, err := pub.publish(t.Context(), "guest", home, filepath.Join(dir, "installed"), nil, runtime)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(batch)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, version), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// No publishing client survives Wait. The only connection to the reader is
// HTTP over a private Unix socket, outside the guest's loopback-only network.
func TestPoolBootstrapAfterPublisherExit(t *testing.T) {
	if dir := os.Getenv("TEST_BOOT_PUBLISH"); dir != "" {
		publishFixture(t, dir)
		return
	}
	binary := os.Getenv("TEST_BOOT_GATEWAY_BINARY")
	if binary == "" {
		t.Skip("run sandbox-gateway/scripts/test-pool-bootstrap.sh")
	}
	dir, err := os.MkdirTemp("/tmp", "boot-contract-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	data, err := os.ReadFile(os.Getenv("TEST_BOOT_RUNTIME"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runtime.tgz"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	dsn := databasetest.PostgresDSN(t)
	cfg := databasetest.S3Server(t)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPoolBootstrapAfterPublisherExit$")
	cmd.Env = append(os.Environ(), "TEST_BOOT_PUBLISH="+dir, "TEST_BOOT_DSN="+dsn, "TEST_BOOT_OBJECTS="+cfg.Endpoint)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("publisher: %v %s", err, out)
	}
	t.Log("publisher exited with both versions committed")
	store := bootStore(t, dsn, cfg.Endpoint)
	listener, err := net.Listen("unix", filepath.Join(dir, "reader"))
	if err != nil {
		t.Fatal(err)
	}
	reader := http.Server{Handler: BundleHandler{Store: store}}
	defer func() { _ = reader.Close() }()
	go func() { _ = reader.Serve(listener) }()
	peer := exec.CommandContext(t.Context(), "unshare", "--net", "bash", "-ec", `ip link set lo up; ip -br addr; exec "$1" -test.v -test.run=^TestIsolatedPoolBootstrap$`, "bootstrap", binary)
	peer.Env = append(os.Environ(), "TEST_BOOT_DIR="+dir)
	out, err := peer.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
}
