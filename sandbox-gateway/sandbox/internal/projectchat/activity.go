package projectchat

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// workspaceJobs catches terminal commands and detached dev services in any
// checkout of this project. The resident runtime, IDE, idle interactive shells
// and the CLI hosts themselves are infrastructure, not background jobs.
func workspaceJobs(workspace string, live []*worker) (bool, error) {
	workers := map[int]bool{os.Getpid(): true}
	for _, w := range live {
		workers[w.cmd.Process.Pid] = true
	}
	return activeJobs("/proc", workspace, workers)
}

func activeJobs(proc, workspace string, workers map[int]bool) (bool, error) {
	entries, err := os.ReadDir(proc)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == 1 || workers[pid] {
			continue
		}
		dir := filepath.Join(proc, entry.Name())
		cwd, err := os.Readlink(filepath.Join(dir, "cwd"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		if err != nil || (!inside(workspace, cwd) && !inside(sourceDir(workspace), cwd)) {
			continue
		}
		job, err := workspaceProcess(dir, workers)
		if errors.Is(err, os.ErrNotExist) {
			// The process exited between reading its cwd and stat.
			continue
		}
		if err != nil || job {
			return job, err
		}
	}
	return false, nil
}

func workspaceProcess(dir string, workers map[int]bool) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return false, err
	}
	stat := string(raw)
	end := strings.LastIndexByte(stat, ')')
	begin := strings.IndexByte(stat, '(')
	if begin < 0 || end <= begin {
		return false, errors.New("invalid process name")
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 5 {
		return false, errors.New("incomplete process information")
	}
	parent, err := strconv.Atoi(fields[1])
	// PID 1 also adopts detached workspace jobs when the runtime is the
	// container entrypoint. Only skip children of ordinary worker processes.
	if err != nil || (parent != 1 && workers[parent]) {
		return false, err
	}
	args, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return false, err
	}
	return !isInfrastructure(stat[begin+1:end], string(args), fields[4]), nil
}

func isInfrastructure(name, command, tty string) bool {
	switch name {
	case "code-server", "grasp-bootstrap", "sshd", "Xvfb", "x11vnc":
		return true
	case "node", "nodejs", "MainThread":
		return strings.Contains(command, "/code-server/") || strings.Contains(command, "/codex/bin/codex")
	case "sh", "bash", "dash", "zsh", "fish":
		return tty != "0" && !strings.Contains(command, "\x00-c\x00")
	}
	return false
}
