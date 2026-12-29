// Package metrics samples the local sandbox once, independent of viewers.
package metrics

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cocofhu/grasp/link"
)

const group = "/sys/fs/cgroup/"

type Sampler struct {
	mu      sync.Mutex
	samples []link.MetricSample
	changed chan struct{}
}

func New(ctx context.Context) *Sampler {
	s := &Sampler{changed: make(chan struct{})}
	go s.run(ctx)
	return s
}

type counters struct {
	at          time.Time
	cpu, rx, tx float64
}

func read(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}
func number(text string) float64 {
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return -1
	}
	return n
}
func field(text, key string) float64 {
	for line := range strings.SplitSeq(text, "\n") {
		cols := strings.Fields(line)
		if len(cols) > 1 && cols[0] == key {
			return number(cols[1])
		}
	}
	return -1
}

func measure(prev counters, c counters, limit float64) map[string]float64 {
	out := map[string]float64{}
	delta := c.at.Sub(prev.at).Seconds()
	if prev.at.IsZero() || delta <= 0 || delta > 35 {
		return out
	}
	if c.cpu >= prev.cpu && prev.cpu >= 0 {
		cores := (c.cpu - prev.cpu) / delta
		out["cores"] = cores
		if limit > 0 {
			out["cpu"] = cores * 100 / limit
			out["cpuLimit"] = limit
		}
	}
	if prev.rx >= 0 && c.rx >= prev.rx {
		out["rx"] = (c.rx - prev.rx) / delta
	}
	if prev.tx >= 0 && c.tx >= prev.tx {
		out["tx"] = (c.tx - prev.tx) / delta
	}
	return out
}

func collect(prev counters) (counters, map[string]float64) {
	c := counters{at: time.Now(), cpu: -1, rx: -1, tx: -1}
	quota, used, capacity := -1.0, -1.0, -1.0
	tmpfsWorkspace, container := os.LookupEnv(link.TmpfsWorkspaceEnv)
	vm := !container && os.Getenv("E2B_SANDBOX_ID") != ""
	if vm {
		cpus := strings.Fields(strings.SplitN(read("/proc/stat"), "\n", 2)[0])
		if len(cpus) >= 9 {
			c.cpu = 0
			for _, i := range []int{1, 2, 3, 6, 7, 8} {
				c.cpu += number(cpus[i]) / 100
			}
			quota = float64(runtime.NumCPU())
		}
		info := read("/proc/meminfo")
		capacity = field(info, "MemTotal:") * 1024
		if available := field(info, "MemAvailable:"); available >= 0 {
			used = capacity - available*1024
		}
	} else {
		if usage := field(read(group+"cpu.stat"), "usage_usec"); usage >= 0 {
			c.cpu = usage / 1e6
		}
		if maxCPU := strings.Fields(read(group + "cpu.max")); len(maxCPU) == 2 && number(maxCPU[1]) > 0 {
			quota = number(maxCPU[0]) / number(maxCPU[1])
		}
		used = number(read(group + "memory.current"))
		if used >= 0 {
			used = max(0, used-max(0, field(read(group+"memory.stat"), "inactive_file")))
		}
		capacity = number(read(group + "memory.max"))
	}
	for row := range strings.SplitSeq(read("/proc/net/dev"), "\n") {
		dev, rest, ok := strings.Cut(row, ":")
		if !ok || strings.TrimSpace(dev) != "eth0" {
			continue
		}
		if fields := strings.Fields(rest); len(fields) >= 16 {
			c.rx = number(fields[0])
			c.tx = number(fields[8])
		}
	}
	values := measure(prev, c, quota)
	if used >= 0 {
		values["memoryBytes"] = used
		if capacity > 0 {
			values["memoryLimit"] = capacity
			values["memory"] = 100 * used / capacity
		}
	}
	workspace := os.Getenv("WORKSPACE_DIR")
	if workspace == "" {
		workspace = "/root/workspace"
	}
	// A private-looking bind mount can be shared with another container.
	// Require both the launcher's approval and the guest's mount checks.
	if vm || (tmpfsWorkspace == workspace && workspaceTmpfs(workspace, read("/proc/self/mountinfo"))) {
		var fs syscall.Statfs_t
		if syscall.Statfs(workspace, &fs) == nil {
			addDisk(values, fs, vm)
		}
	}
	return c, values
}

// Encode the literal path once, as the kernel does in mountinfo. For
// example, a literal backslash followed by 040 must not match a space.
var mountPath = strings.NewReplacer("\\", "\\134", " ", "\\040", "\t", "\\011", "\n", "\\012")

// A PVC subPath has a non-root mount root. Propagated mounts have
// additional fields before the separator. Reject either and any aliases.
func workspaceTmpfs(workspace, mounts string) bool {
	workspace = mountPath.Replace(workspace)
	var device string
	uses := make(map[string]int)
	for line := range strings.SplitSeq(mounts, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		fields := strings.Fields(before)
		if len(fields) < 5 {
			continue
		}
		uses[fields[2]]++
		if fields[4] != workspace {
			continue
		}
		if device != "" || !ok || len(fields) != 6 || fields[3] != "/" || !strings.HasPrefix(after, "tmpfs ") {
			return false
		}
		device = fields[2]
	}
	// A bind of the whole tmpfs still has root "/" but may also back another mount.
	return device != "" && uses[device] == 1
}

func addDisk(values map[string]float64, fs syscall.Statfs_t, vm bool) {
	// Recheck the filesystem type in case the mount changed before statfs.
	const tmpfsMagic = 0x01021994
	if (!vm && fs.Type != tmpfsMagic) || fs.Bsize <= 0 || fs.Blocks == 0 || fs.Bfree > fs.Blocks {
		return
	}
	values["diskBytes"] = float64(fs.Blocks-fs.Bfree) * float64(fs.Bsize)
	values["diskLimit"] = float64(fs.Blocks) * float64(fs.Bsize)
	values["disk"] = values["diskBytes"] * 100 / values["diskLimit"]
}

func (s *Sampler) run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var seed [16]byte
	_, _ = rand.Read(seed[:])
	boot := hex.EncodeToString(seed[:])
	var prev counters
	for seq := int64(1); ; seq++ {
		now, values := collect(prev)
		elapsed := now.at.Sub(prev.at).Milliseconds()
		if prev.at.IsZero() {
			elapsed = 0
		}
		prev = now
		s.mu.Lock()
		s.samples = append(s.samples, link.MetricSample{Version: 1, Boot: boot, At: now.at.UnixMilli(), Sequence: seq, Millis: elapsed, Values: values})
		if len(s.samples) > 12 {
			s.samples = s.samples[1:]
		}
		close(s.changed)
		s.changed = make(chan struct{})
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Stream replays a bounded tail before sending live measurements.
func (s *Sampler) Stream(ctx context.Context, c net.Conn) {
	var seq int64
	encoder := json.NewEncoder(c)
	for {
		s.mu.Lock()
		buffer := append([]link.MetricSample{}, s.samples...)
		changed := s.changed
		s.mu.Unlock()
		for _, sample := range buffer {
			if sample.Sequence <= seq {
				continue
			}
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if encoder.Encode(sample) != nil {
				return
			}
			seq = sample.Sequence
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}
