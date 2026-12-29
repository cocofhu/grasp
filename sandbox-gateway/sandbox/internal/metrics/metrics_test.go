package metrics

import (
	"encoding/json"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func TestRatesAndReset(t *testing.T) {
	a := counters{at: time.Now(), cpu: 20, rx: 100, tx: 200}
	b := counters{at: a.at.Add(10 * time.Second), cpu: 32, rx: 200, tx: 500}
	m := measure(a, b, 4)
	if m["cpu"] != 30 || m["cores"] != 1.2 || m["rx"] != 10 || m["tx"] != 30 {
		t.Fatal(m)
	}
	if _, ok := measure(a, b, -1)["cpu"]; ok {
		t.Fatal("unknown quota")
	}
	if len(measure(counters{}, a, 4)) != 0 {
		t.Fatal("first sample should have no rate")
	}
	b.cpu = 0
	if _, ok := measure(a, b, 4)["cpu"]; ok {
		t.Fatal("reset")
	}
}
func TestSubscriptionsShareSample(t *testing.T) {
	s := New(t.Context())
	var boot string
	for range 2 {
		r, w := net.Pipe()
		defer r.Close()
		defer w.Close()
		go s.Stream(t.Context(), w)
		var sample link.MetricSample
		_ = r.SetReadDeadline(time.Now().Add(time.Second))
		if err := json.NewDecoder(r).Decode(&sample); err != nil || sample.Sequence != 1 || sample.Boot == "" || boot != "" && sample.Boot != boot {
			t.Fatal(sample, err)
		}
		boot = sample.Boot
	}
}

func TestWorkspaceDiskScope(t *testing.T) {
	const (
		workspace = "/root/workspace"
		private   = "30 15 0:28 / /root/workspace rw,nosuid - tmpfs tmpfs rw,size=65536k"
		root      = "15 1 0:20 / / rw - overlay overlay rw"
	)
	for _, tc := range []struct {
		name, mounts string
		want         bool
	}{
		{"missing", "", false},
		{"overlay", root, false},
		{"local PVC", "36 15 8:1 /volumes/pv/workspace /root/workspace rw - ext4 /dev/vda1 rw", false},
		{"disk emptyDir", "37 15 8:1 /kubelet/pods/p/volumes/work /root/workspace rw - xfs /dev/vda1 rw", false},
		{"unknown exclusive use", "38 15 8:1 / /root/workspace rw - ext4 /dev/vda1 rw", false},
		{"shared tmpfs subtree", "39 15 0:29 /user /root/workspace rw - tmpfs tmpfs rw", false},
		{"other path", "40 15 0:30 / /root/workspace-old rw - tmpfs tmpfs rw", false},
		{"stacked", private + "\n" + private, false},
		{"aliased tmpfs", "42 15 0:28 / /dev/shm rw - tmpfs tmpfs rw\n" + private, false},
		{"malformed", "41 15 0:31 / /root/workspace rw", false},
		{"propagated volume", "30 15 0:28 / /root/workspace rw master:155 - tmpfs tmpfs rw,size=65536k", false},
		{"shared mount", "30 15 0:28 / /root/workspace rw shared:8 - tmpfs tmpfs rw,size=65536k", false},
		{"private tmpfs", root + "\n" + private, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := workspaceTmpfs(workspace, tc.mounts); got != tc.want {
				t.Fatalf("workspaceTmpfs = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDiskSample(t *testing.T) {
	const ext4, tmpfs = 0xef53, 0x01021994
	fs := syscall.Statfs_t{Type: ext4, Bsize: 4096, Blocks: 16, Bfree: 12}
	values := map[string]float64{}
	addDisk(values, fs, false)
	if len(values) != 0 {
		t.Fatalf("node filesystem after remount: %v", values)
	}
	addDisk(values, fs, true)
	if values["diskBytes"] != 16384 || values["diskLimit"] != 65536 || values["disk"] != 25 {
		t.Fatal(values)
	}
	values = map[string]float64{}
	fs.Type = tmpfs
	addDisk(values, fs, false)
	if values["diskBytes"] != 16384 || values["diskLimit"] != 65536 || values["disk"] != 25 {
		t.Fatal(values)
	}
	fs.Blocks = 0
	values = map[string]float64{}
	addDisk(values, fs, false)
	if len(values) != 0 {
		t.Fatalf("invalid capacity: %v", values)
	}
}

func TestWorkspaceMountEscapes(t *testing.T) {
	for _, tc := range []struct{ dir, encoded string }{
		{"/root/my workspace", "/root/my\\040workspace"},
		{"/root/work\tspace", "/root/work\\011space"},
		{"/root/work\nspace", "/root/work\\012space"},
		{"/root/my\\040workspace", "/root/my\\134040workspace"},
	} {
		line := "30 15 0:28 / " + tc.encoded + " rw - tmpfs tmpfs rw,size=65536k"
		if !workspaceTmpfs(tc.dir, line) || workspaceTmpfs(tc.encoded, line) {
			t.Errorf("ambiguous mount point for %q", tc.dir)
		}
	}
}
