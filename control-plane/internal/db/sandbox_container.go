package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/sandboxagents"
)

// SandboxAgentPrefix goes before the id of a coding agent in the template of its sandbox.
const SandboxAgentPrefix = "agent:"

// MaxSandboxOutput is what a command can print. The rest is dropped, or one command could fill the
// memory of the control plane.
const MaxSandboxOutput = 1 << 20

// ErrNoContainerEngine means that this server cannot run sandboxes.
var ErrNoContainerEngine = errors.New("sandboxes need Docker on the server of the control plane")

// SandboxContainerName is the docker/nerdctl name for a sandbox.
func SandboxContainerName(sandboxID string) string {
	id := strings.ReplaceAll(sandboxID, "-", "")
	if len(id) > 12 {
		id = id[:12]
	}
	return "norix-sandbox-" + id
}

func containerEngine() (string, error) {
	if HostedMode() {
		return "", ErrHostedSandbox
	}
	for _, engine := range []string{"docker", "nerdctl"} {
		if _, err := exec.LookPath(engine); err == nil {
			return engine, nil
		}
	}
	return "", ErrNoContainerEngine
}

var engineCheck struct {
	sync.Mutex
	at time.Time
	ok bool
}

// SandboxesAvailable says if sandboxes can start here. The image of the panel has the docker program
// but, by default, not the access to Docker, so it asks Docker. The answer is kept for some seconds.
func SandboxesAvailable(ctx context.Context) bool {
	engine, err := containerEngine()
	if err != nil {
		return false
	}
	engineCheck.Lock()
	defer engineCheck.Unlock()
	if time.Since(engineCheck.at) > 15*time.Second {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		engineCheck.ok = exec.CommandContext(ctx, engine, "ps", "-q", "--last", "1").Run() == nil
		engineCheck.at = time.Now()
	}
	return engineCheck.ok
}

func sandboxImageForTemplate(template string) string {
	if id, ok := strings.CutPrefix(template, SandboxAgentPrefix); ok {
		agent, _ := sandboxagents.ByID(id)
		return agent.Image
	}
	if image, ok := strings.CutPrefix(template, SandboxImagePrefix); ok {
		return image
	}
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "python", "python3":
		return "python:3.12-alpine"
	case "node", "nodejs":
		return "node:20-alpine"
	case "go", "golang":
		return "golang:1.22-alpine"
	default:
		return "alpine:3.20"
	}
}

// EnsureSandboxContainer starts the container of a sandbox if it is not running. The container ends
// on its own when the sandbox expires, also when no control plane is there to remove it (#376).
func EnsureSandboxContainer(ctx context.Context, item Sandbox) error {
	engine, err := containerEngine()
	if err != nil {
		return err
	}
	left := int(math.Ceil(time.Until(item.ExpiresAt).Seconds()))
	if left <= 0 {
		return fmt.Errorf("sandbox %s has expired", item.Name)
	}
	name := SandboxContainerName(item.ID)
	disk := sandboxDiskBytes()
	out, err := exec.CommandContext(ctx, engine, "inspect", "-f", "{{.State.Running}}", name).CombinedOutput()
	if err == nil && strings.TrimSpace(string(out)) == "true" {
		return nil
	}
	_ = exec.CommandContext(ctx, engine, "rm", "-f", name).Run()

	memory := fmt.Sprintf("%dm", item.MemoryMB)
	args := []string{
		"run", "-d", "--rm", "--init",
		"--name", name,
		"--memory", memory, "--memory-swap", memory,
		"--cpus", strconv.Itoa(int(item.CPU)),
		"--pids-limit", "512",
		"--security-opt", "no-new-privileges",
		"--cap-drop", "ALL",
		"--ulimit", "core=0",
		// One file. RemoveSandboxesOverDisk looks at all of them together.
		"--ulimit", fmt.Sprintf("fsize=%d", disk),
		"--label", "norix.sandbox_id=" + item.ID,
		"--label", "norix.sandbox=1",
	}
	// What installing packages needs.
	for _, capability := range []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "KILL", "SETGID", "SETUID"} {
		args = append(args, "--cap-add", capability)
	}
	if engine == "docker" {
		// Also when somebody turned the profile off for the other containers of the server.
		args = append(args, "--security-opt", "seccomp=builtin", "--cgroupns", "private")
	}
	if envOn("NORIX_SANDBOX_READ_ONLY") {
		// Only in memory, so it counts for the memory limit.
		args = append(args, "--read-only", "--tmpfs", "/tmp", "--tmpfs", "/root")
	}
	if item.EgressMode != "open" {
		args = append(args, "--network", "none")
	}
	args = append(args, sandboxImageForTemplate(item.Template), "sleep", strconv.Itoa(left))
	if out, err := exec.CommandContext(ctx, engine, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("start sandbox container: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ExecInSandbox runs a command in the container of the sandbox. The exit code is 124 when it takes
// more than timeout; the command is stopped inside the container too.
func ExecInSandbox(ctx context.Context, item Sandbox, argv []string, timeout time.Duration) (string, int32, error) {
	engine, err := containerEngine()
	if err != nil {
		return "", 1, err
	}
	if err := EnsureSandboxContainer(ctx, item); err != nil {
		return "", 1, err
	}
	seconds := strconv.Itoa(max(int(timeout.Seconds()), 1))
	args := append([]string{"exec", SandboxContainerName(item.ID), "timeout", "-s", "KILL", seconds}, argv...)
	runCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, engine, args...)
	output := &limitedOutput{}
	cmd.Stdout, cmd.Stderr = output, output
	started := time.Now()
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return output.String(), 0, nil
	case time.Since(started) >= timeout:
		return output.String() + fmt.Sprintf("\n(stopped after %ss)\n", seconds), 124, nil
	case errors.As(err, &exit):
		return output.String(), int32(exit.ExitCode()), nil
	default:
		return output.String(), 1, err
	}
}

// removeSandboxContainer works also when the request was cancelled.
func removeSandboxContainer(ctx context.Context, name string) error {
	engine, err := containerEngine()
	if err != nil {
		return nil // Nothing can be running.
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, engine, "rm", "-f", name).CombinedOutput()
	if err != nil && !strings.Contains(strings.ToLower(string(out)), "no such container") {
		return fmt.Errorf("remove %s: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// sandboxContainers lists the names of the sandbox containers of this server.
func sandboxContainers(ctx context.Context) ([]string, error) {
	engine, err := containerEngine()
	if err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, engine, "ps", "-a", "--filter", "label=norix.sandbox=1", "--format", "{{.Names}}").Output()
	return strings.Fields(string(out)), err
}

// sandboxDiskBytes is what a sandbox can write (NORIX_SANDBOX_DISK_MB).
func sandboxDiskBytes() int64 {
	if mb, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("NORIX_SANDBOX_DISK_MB")), 10, 32); err == nil && mb > 0 {
		return mb << 20
	}
	return 5 << 30
}

// writtenBySandboxes maps the name of each container to the bytes that it wrote on the disk.
func writtenBySandboxes(ctx context.Context, names []string) (map[string]int64, error) {
	engine, err := containerEngine()
	if err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// It fails when one of them has just ended, and prints the others.
	out, err := exec.CommandContext(ctx, engine, append([]string{"inspect", "-s", "-f", "{{.Name}} {{.SizeRw}}"}, names...)...).Output()
	written := map[string]int64{}
	for line := range strings.Lines(string(out)) {
		var name string
		var bytes int64
		if _, scanErr := fmt.Sscan(line, &name, &bytes); scanErr == nil {
			written[strings.TrimPrefix(name, "/")] = bytes
		}
	}
	if len(written) == 0 {
		return nil, err
	}
	return written, nil
}

type limitedOutput struct{ buf bytes.Buffer }

func (o *limitedOutput) Write(p []byte) (int, error) {
	if free := MaxSandboxOutput - o.buf.Len(); free > 0 {
		o.buf.Write(p[:min(free, len(p))])
	}
	return len(p), nil
}

func (o *limitedOutput) String() string {
	if o.buf.Len() >= MaxSandboxOutput {
		return o.buf.String() + "\n(output cut at 1 MiB)\n"
	}
	return o.buf.String()
}
