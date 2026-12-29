package docker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/logging"

	"github.com/cocofhu/grasp/link"
)

// cmdRunner executes docker CLI commands (overridable in unit tests).
type cmdRunner func(ctx context.Context, timeout time.Duration, args ...string) (string, error)

// Driver runs sandboxes as containers via the host docker CLI. It publishes
// public ports on the host (bindIP:ephemeral). CDP/noVNC stay on the container
// network and are reported via the container IP (not -p).
type Driver struct {
	network    string
	namePrefix string
	shmSize    string
	run        cmdRunner
}

// Options configures the docker driver.
type Options struct {
	Network    string
	NamePrefix string
	ShmSize    string
}

// New builds a docker driver.
func New(o Options) *Driver {
	if o.NamePrefix == "" {
		o.NamePrefix = "sbx-"
	}
	if o.ShmSize == "" {
		o.ShmSize = "1g"
	}
	return &Driver{
		network:    o.Network,
		namePrefix: o.NamePrefix,
		shmSize:    o.ShmSize,
		run:        run,
	}
}

func (d *Driver) Name() string { return "docker" }

// ImagePresent reports whether the image ref exists locally (docker image inspect).
func (d *Driver) ImagePresent(ctx context.Context, image string) (bool, error) {
	image = strings.TrimSpace(image)
	if image == "" {
		return false, fmt.Errorf("empty image")
	}
	_, err := d.run(ctx, 15*time.Second, "image", "inspect", image)
	if err == nil {
		return true, nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "no such image") || strings.Contains(msg, "not found") {
		return false, nil
	}
	return false, err
}

// PullImage fetches the image ref. Timeout is owned by ctx (FinalizeTimeout);
// do not squeeze multi-GB pulls into the 90s docker run budget.
func (d *Driver) PullImage(ctx context.Context, image string) error {
	image = strings.TrimSpace(image)
	if image == "" {
		return fmt.Errorf("empty image")
	}
	// Use remaining ctx deadline when set; otherwise allow a long cold pull.
	timeout := 20 * time.Minute
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 {
			timeout = rem
		}
	}
	if _, err := d.run(ctx, timeout, "pull", image); err != nil {
		return fmt.Errorf("docker pull %s: %w", image, err)
	}
	return nil
}

// containerName derives the docker container name from a gateway id.
func (d *Driver) containerName(id string) string { return d.namePrefix + id }

func (d *Driver) Create(ctx context.Context, spec driver.Spec) (*driver.Handle, error) {
	name := d.containerName(spec.ID)

	// --privileged is required for the sandbox image's inner dockerd (DinD).
	// Without it startup.sh fails unless SKIP_INNER_DOCKER=1.
	args := []string{
		"run", "-d", "--name", name, "--privileged",
		"--label", "sandbox-gateway.io/id=" + spec.ID,
		"--add-host", "host.docker.internal:host-gateway",
		"--shm-size=" + d.shmSize,
	}
	if spec.ReinstallID != "" {
		args = append(args, "--label", "sandbox-gateway.io/reinstall="+spec.ReinstallID)
	}
	if id := spec.Labels["grasp.gateway.id"]; id != "" {
		args = append(args, "--label", "grasp.gateway.id="+id)
	}
	if spec.Resources.CPUCores > 0 {
		args = append(args, "--cpus", fmt.Sprintf("%.2f", spec.Resources.CPUCores))
	}
	if spec.Resources.MemoryMB > 0 {
		args = append(args, "--memory", fmt.Sprintf("%dm", spec.Resources.MemoryMB))
	}
	if spec.WorkspaceDir != "" {
		args = append(args, "-e", "WORKSPACE_DIR="+spec.WorkspaceDir)
	}
	if d.network != "" {
		args = append(args, "--network", d.network)
	}
	if spec.Config != nil && spec.Config.HostPath != "" {
		dst := spec.Config.ConfigRoot
		if dst == "" {
			dst = "/root/.cursor"
		}
		args = append(args, "-v", spec.Config.HostPath+":"+dst+":rw")
	}
	// Volumes and host paths can be reused across sandboxes. Even a whole
	// tmpfs mounted this way may have no visible aliases inside the guest.
	var tmpfsWorkspace string
	if len(spec.Mounts) == 0 && (spec.Config == nil || spec.Config.HostPath == "") {
		tmpfsWorkspace = spec.WorkspaceDir
	}
	args = append(args, "-e", link.TmpfsWorkspaceEnv+"="+tmpfsWorkspace)
	for k, v := range spec.Env {
		if k == "WORKSPACE_DIR" || k == link.TmpfsWorkspaceEnv {
			continue
		}
		if k == "SANDBOX_INJECT_HEADERS" {
			continue
		}
		args = append(args, "-e", k+"="+v)
	}
	for _, mt := range spec.Mounts {
		args = append(args, "-v", mt)
	}
	if ticket := spec.Env["SANDBOX_INJECT_HEADERS"]; ticket != "" {
		name, err := bootEnvFile(ticket)
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.Remove(name) }()
		args = append(args, "--env-file", name)
	}
	args = append(args, spec.Image)

	// docker run stays short: image must already be local (service ensures pull
	// under FinalizeTimeout with status=pulling before calling Create).
	if _, err := d.run(ctx, 90*time.Second, args...); err != nil {
		return nil, fmt.Errorf("docker run: %w", err)
	}

	if failure := d.startFailure(ctx, name); failure != "" {
		_ = d.Destroy(context.WithoutCancel(ctx), spec.ID)
		return nil, fmt.Errorf("container failed at startup: %s", failure)
	}
	return &driver.Handle{ID: spec.ID, Name: name, Status: driver.StatusRunning}, nil
}

func (d *Driver) Start(ctx context.Context, id string) error {
	_, err := d.run(ctx, 30*time.Second, "start", d.containerName(id))
	return err
}

func (d *Driver) Stop(ctx context.Context, id string) error {
	_, err := d.run(ctx, 30*time.Second, "stop", d.containerName(id))
	return err
}

func (d *Driver) Destroy(ctx context.Context, id string) error {
	return d.destroyByName(ctx, d.containerName(id), true)
}

// Reinstall removes the container and creates it again. preserveData keeps
// anonymous volumes (docker rm without -v); false passes -v to wipe them.
// Named host bind-mounts from Spec.Mounts / Config.HostPath are never deleted.
func (d *Driver) Reinstall(ctx context.Context, spec driver.Spec, preserveData bool) error {
	name := d.containerName(spec.ID)
	logging.WarnErr(d.destroyByName(ctx, name, !preserveData), "docker reinstall pre-destroy", map[string]any{
		"container":     name,
		"preserve_data": preserveData,
	})
	_, err := d.Create(ctx, spec)
	return err
}

func (d *Driver) destroyByName(ctx context.Context, name string, removeVolumes bool) error {
	args := []string{"rm", "-f"}
	if removeVolumes {
		args = append(args, "-v")
	}
	args = append(args, name)
	_, err := d.run(ctx, 30*time.Second, args...)
	if isNoSuchContainer(err) {
		return nil
	}
	return err
}

func isNoSuchContainer(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such container") || strings.Contains(msg, "no such object")
}

func (d *Driver) Get(ctx context.Context, id string) (*driver.Handle, error) {
	name := d.containerName(id)
	st, err := d.status(ctx, name)
	if err != nil {
		return nil, err
	}
	h := &driver.Handle{ID: id, Name: name, Status: st}
	return h, nil
}

func (d *Driver) List(ctx context.Context) ([]*driver.Handle, error) {
	out, err := d.run(ctx, 15*time.Second, "ps", "-a",
		"--filter", "name="+d.namePrefix,
		"--format", "{{.Names}}\t{{.State}}\t{{.CreatedAt}}")
	if err != nil {
		return nil, err
	}
	var handles []*driver.Handle
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		id, owned := strings.CutPrefix(name, d.namePrefix)
		if !owned || id == "" {
			continue
		}
		h := &driver.Handle{
			ID:     id,
			Name:   name,
			Status: mapState(strings.TrimSpace(parts[1])),
		}
		if len(parts) >= 3 {
			h.CreatedAt = parseDockerCreatedAt(parts[2])
		}
		handles = append(handles, h)
	}
	return handles, nil
}

func parseDockerCreatedAt(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05 -0700 MST",
		time.RFC3339Nano,
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (d *Driver) ReinstallID(ctx context.Context, id string) (string, error) {
	out, err := d.run(ctx, 10*time.Second, "inspect", "--format", `{{index .Config.Labels "sandbox-gateway.io/reinstall"}}`, d.containerName(id))
	if isNoSuchContainer(err) {
		return "", nil
	}
	return strings.TrimSpace(out), err
}

func (d *Driver) Status(ctx context.Context, id string) (driver.Status, error) {
	return d.status(ctx, d.containerName(id))
}

func (d *Driver) status(ctx context.Context, name string) (driver.Status, error) {
	out, err := d.run(ctx, 10*time.Second, "inspect", "--format", "{{.State.Status}}", name)
	if err != nil {
		if isNoSuchContainer(err) {
			return driver.StatusNotFound, nil
		}
		return "", fmt.Errorf("inspect sandbox status: %w", err)
	}
	return mapState(strings.TrimSpace(out)), nil
}

// Logs returns combined PID1 stdout/stderr via `docker logs --tail` (non-follow).
func (d *Driver) Logs(ctx context.Context, id string, tail int) (string, error) {
	if tail <= 0 {
		tail = 5000
	}
	name := d.containerName(id)
	out, err := d.run(ctx, 30*time.Second, "logs", "--tail", fmt.Sprintf("%d", tail), name)
	if err != nil {
		if isNoSuchContainer(err) {
			return "", fmt.Errorf("sandbox %s not found", id)
		}
		return "", fmt.Errorf("docker logs: %w", err)
	}
	return out, nil
}

func mapState(s string) driver.Status {
	switch s {
	case "running":
		return driver.StatusRunning
	case "created", "restarting", "paused":
		return driver.StatusPending
	case "exited", "dead", "stopped":
		return driver.StatusStopped
	case "", "not_found":
		return driver.StatusNotFound
	default:
		return driver.StatusStopped
	}
}

func run(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(stdout.String()), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Capture diagnostics before removing a workload that exited immediately.
func (d *Driver) startFailure(ctx context.Context, name string) string {
	status, err := d.status(ctx, name)
	if err != nil || status != driver.StatusStopped {
		return ""
	}
	out, err := d.run(ctx, 10*time.Second, "inspect", "--format", "{{.State.ExitCode}}", name)
	if err != nil {
		return "container stopped"
	}
	exitCode := strings.TrimSpace(out)
	logs, err := d.run(ctx, 10*time.Second, "logs", "--tail", "20", name)
	if err != nil {
		return fmt.Sprintf("exit %s", exitCode)
	}
	logs = strings.TrimSpace(logs)
	if logs == "" {
		return fmt.Sprintf("exit %s", exitCode)
	}
	return fmt.Sprintf("exit %s: %s", exitCode, logs)
}
