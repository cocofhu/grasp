package projectchat

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// workerJobs protects jobs that could be stopped when this worker closes its
// Agent. A different worker may use the same checkout. Detached services adopted
// by init are covered by the project-wide workspaceJobs check instead.
func workerJobs(pid int) (bool, error) {
	return workerJobsIn("/proc", pid)
}

func workerJobsIn(proc string, pid int) (bool, error) {
	seen := map[int]bool{pid: true}
	queue := []int{pid}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		children, err := workerChildren(filepath.Join(proc, strconv.Itoa(parent), "task"))
		if err != nil {
			return false, err
		}
		for _, child := range children {
			if seen[child] {
				continue
			}
			seen[child] = true
			dir := filepath.Join(proc, strconv.Itoa(child))
			raw, err := os.ReadFile(filepath.Join(dir, "cmdline"))
			if errors.Is(err, os.ErrNotExist) {
				continue // exited since the child list was read
			}
			if err != nil {
				return false, err
			}
			if len(raw) == 0 {
				// A live child can have an empty command line during exec.
				// Only ignore an exited child or a confirmed zombie.
				stat, err := os.ReadFile(filepath.Join(dir, "stat"))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return false, err
				}
				status := string(stat)
				if !strings.HasPrefix(status[strings.LastIndexByte(status, ')')+1:], " Z ") {
					return true, nil
				}
				continue
			}
			if !workerHost(strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")) {
				return true, nil
			}
			// A resident MCP or Agent may itself have started a build or service.
			queue = append(queue, child)
		}
	}
	return false, nil
}

// Linux lists children per thread. Reading just the thread group leader can
// miss commands started by another Go or Node thread. Avoid a full /proc scan
// for each worker on every idle check.
func workerChildren(tasks string) ([]int, error) {
	threads, err := os.ReadDir(tasks)
	if err != nil {
		return nil, err
	}
	var children []int
	for _, thread := range threads {
		dir := filepath.Join(tasks, thread.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "children"))
		if errors.Is(err, os.ErrNotExist) {
			if _, statErr := os.Stat(dir); errors.Is(statErr, os.ErrNotExist) {
				continue // thread exited, not a missing kernel interface
			}
		}
		if err != nil {
			return nil, err
		}
		for name := range strings.FieldsSeq(string(raw)) {
			pid, err := strconv.Atoi(name)
			if err != nil || pid <= 0 {
				return nil, errors.New("invalid child pid")
			}
			children = append(children, pid)
		}
	}
	return children, nil
}

// Only known idle transports may remain after the worker's activity probe
// succeeds. ACP terminal jobs can be direct children of the worker too.
func workerHost(argv []string) bool {
	switch filepath.Base(argv[0]) {
	case "node", "nodejs", "python", "python3", "bun":
		if len(argv) < 2 {
			return false
		}
		argv = argv[1:]
	}
	command, args := filepath.Base(argv[0]), argv[1:]
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	switch command {
	case "codex", "codex.js":
		return first == "app-server"
	case "opencode", "opencode.exe":
		return first == "serve"
	case "pi", "cli.js":
		return first == "--mode" && len(args) > 1 && args[1] == "rpc"
	case "kimi", "hermes", "kiro-cli", "agy", "traecli", "qodercli", "dsh", "bin.js":
		return slices.Contains(args, "acp") || slices.Contains(args, "--acp")
	case "grok":
		return first == "--no-auto-update" && slices.Contains(args, "stdio")
	case "backend", "grasp-runner":
		return first == "mcp" && len(args) > 1 && args[1] == "--stdio"
	case "grasp-desktop":
		return first == "mcp" || first == "browser-mcp"
	case "chrome-devtools-mcp", "chrome-devtools-mcp.js", "blender-mcp", "codex-code-mode-host":
		return true
	}
	return filepath.Base(filepath.Dir(argv[0])) == "grasp-cursor-sdk" &&
		strings.HasPrefix(command, "bridge-") && strings.HasSuffix(command, ".mjs")
}
