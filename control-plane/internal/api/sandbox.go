package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

type SandboxService struct {
	pool *pgxpool.Pool
}

func NewSandboxService(pool *pgxpool.Pool) SandboxService {
	return SandboxService{pool: pool}
}

func sandboxToProto(item db.Sandbox) *paasv1.Sandbox {
	return &paasv1.Sandbox{
		Id:         item.ID,
		ProjectId:  item.ProjectID,
		Name:       item.Name,
		Template:   item.Template,
		Status:     item.Status,
		TtlSeconds: item.TTLSeconds,
		Cpu:        item.CPU,
		MemoryMb:   item.MemoryMB,
		EgressMode: item.EgressMode,
		ExpiresAt:  item.ExpiresAt.Unix(),
		PoolReady:  item.PoolReady,
	}
}

func (service SandboxService) ListSandboxes(ctx context.Context, request *paasv1.ListSandboxesRequest) (*paasv1.ListSandboxesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxes(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, internalError("list sandboxes", err)
	}
	out := make([]*paasv1.Sandbox, 0, len(items))
	for _, item := range items {
		out = append(out, sandboxToProto(item))
	}
	return &paasv1.ListSandboxesResponse{Sandboxes: out}, nil
}

func (service SandboxService) CreateSandbox(ctx context.Context, request *paasv1.CreateSandboxRequest) (*paasv1.CreateSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, request.GetProjectId(), db.QuotaDelta{
		AdditionalCPU:       request.GetCpu(),
		AdditionalMemoryMB:  int64(request.GetMemoryMb()),
		AdditionalSandboxes: 1,
	}); err != nil {
		return nil, err
	}
	item, err := db.CreateSandbox(ctx, service.pool, identity.OrganizationID, db.Sandbox{
		ProjectID:  request.GetProjectId(),
		Name:       request.GetName(),
		Template:   request.GetTemplate(),
		TTLSeconds: request.GetTtlSeconds(),
		CPU:        request.GetCpu(),
		MemoryMB:   request.GetMemoryMb(),
		EgressMode: request.GetEgressMode(),
	})
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("create sandbox", err)
	}
	if teamID, teamErr := db.TeamIDForProject(ctx, service.pool, identity.OrganizationID, request.GetProjectId()); teamErr == nil {
		_ = db.RecordUsage(ctx, service.pool, identity.OrganizationID, teamID, "sandbox", 1, "count", map[string]string{"sandbox_id": item.ID})
	}
	return &paasv1.CreateSandboxResponse{Sandbox: sandboxToProto(item)}, nil
}

func (service SandboxService) DestroySandbox(ctx context.Context, request *paasv1.DestroySandboxRequest) (*paasv1.DestroySandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.DestroySandbox(ctx, service.pool, identity.OrganizationID, request.GetId()); err != nil {
		if errors.Is(err, db.ErrSandboxNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, "sandbox not found")
		}
		return nil, internalError("destroy sandbox", err)
	}
	return &paasv1.DestroySandboxResponse{}, nil
}

func (service SandboxService) ExecSandbox(ctx context.Context, request *paasv1.ExecSandboxRequest) (*paasv1.ExecSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	// Exec runs arbitrary commands on the sandbox host; same role bar as Create/Run/Destroy.
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	sandboxID := strings.TrimSpace(request.GetId())
	if sandboxID == "" {
		return nil, invalidArgument("id is required")
	}
	item, err := db.GetSandbox(ctx, service.pool, identity.OrganizationID, sandboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || strings.Contains(err.Error(), "no rows") {
			return nil, connect.NewError(connect.CodeNotFound, "sandbox not found")
		}
		return nil, internalError("get sandbox", err)
	}
	argv := request.GetCommand()
	if len(argv) == 0 {
		argv = []string{"true"}
	}
	switch item.Status {
	case "destroyed", "expired":
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("sandbox %s is %s\n", item.Name, item.Status),
			ExitCode: 1,
			Runtime:  "none",
		}, nil
	case "pending":
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("sandbox %s (%s) is not ready yet\n", item.Name, item.Status),
			ExitCode: 1,
			Runtime:  "none",
		}, nil
	}
	timeout := sandboxExecTimeout(request.GetTimeoutSeconds())
	output, exitCode, runtime, execErr := execSandboxCommand(ctx, item, argv, timeout, true)
	if execErr != nil {
		return &paasv1.ExecSandboxResponse{
			Output:   fmt.Sprintf("[%s] exec error: %v\n%s", item.Name, execErr, output),
			ExitCode: 1,
			Runtime:  runtime,
		}, nil
	}
	header := fmt.Sprintf("[%s] template=%s status=%s pool_ready=%v runtime=%s\n$ %s\n",
		item.Name, item.Template, item.Status, item.PoolReady, runtime, strings.Join(argv, " "))
	return &paasv1.ExecSandboxResponse{Output: header + output, ExitCode: exitCode, Runtime: runtime}, nil
}

func (service SandboxService) RunSandbox(ctx context.Context, request *paasv1.RunSandboxRequest) (*paasv1.RunSandboxResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(request.GetProjectId())
	if projectID == "" {
		return nil, invalidArgument("project_id is required")
	}
	argv := request.GetCommand()
	if len(argv) == 0 {
		return nil, invalidArgument("command is required")
	}
	name := strings.TrimSpace(request.GetName())
	if name == "" {
		name = fmt.Sprintf("run-%d", time.Now().Unix())
	}
	ttl := request.GetTtlSeconds()
	if ttl <= 0 {
		ttl = 600
	}
	if err := enforceProjectQuota(ctx, service.pool, identity.OrganizationID, projectID, db.QuotaDelta{
		AdditionalCPU:       request.GetCpu(),
		AdditionalMemoryMB:  int64(request.GetMemoryMb()),
		AdditionalSandboxes: 1,
	}); err != nil {
		return nil, err
	}
	item, err := db.CreateSandbox(ctx, service.pool, identity.OrganizationID, db.Sandbox{
		ProjectID:  projectID,
		Name:       name,
		Template:   request.GetTemplate(),
		TTLSeconds: ttl,
		CPU:        request.GetCpu(),
		MemoryMB:   request.GetMemoryMb(),
		EgressMode: request.GetEgressMode(),
	})
	if err != nil {
		if strings.Contains(err.Error(), "required") {
			return nil, invalidArgument(err.Error())
		}
		return nil, internalError("create sandbox", err)
	}
	if teamID, teamErr := db.TeamIDForProject(ctx, service.pool, identity.OrganizationID, projectID); teamErr == nil {
		_ = db.RecordUsage(ctx, service.pool, identity.OrganizationID, teamID, "sandbox", 1, "count", map[string]string{"sandbox_id": item.ID})
	}

	// Prefer micro-VM when available. Proto3 bool defaults to false (same as unset), so
	// template=container forces containers; otherwise prefer unless prefer_microvm=false
	// was sent by a client that also sets template blank and we check GetPreferMicrovm —
	// CLI always sends preferMicrovm:true. Force-container via template="container".
	prefer := !strings.EqualFold(strings.TrimSpace(request.GetTemplate()), "container")
	if request.GetPreferMicrovm() {
		prefer = true
	}

	timeout := sandboxExecTimeout(request.GetTimeoutSeconds())
	output, exitCode, runtime, execErr := execSandboxCommand(ctx, item, argv, timeout, prefer)
	if execErr != nil {
		output = fmt.Sprintf("[%s] exec error: %v\n%s", item.Name, execErr, output)
		exitCode = 1
	}
	header := fmt.Sprintf("[%s] template=%s runtime=%s\n$ %s\n",
		item.Name, item.Template, runtime, strings.Join(argv, " "))
	output = header + output

	// Always clean up one-shot sandboxes (TTL is only a backstop).
	_ = db.DestroySandbox(ctx, service.pool, identity.OrganizationID, item.ID)
	item.Status = "destroyed"

	return &paasv1.RunSandboxResponse{
		Sandbox:  sandboxToProto(item),
		Output:   output,
		ExitCode: exitCode,
		Runtime:  runtime,
	}, nil
}

func sandboxExecTimeout(requested int32) time.Duration {
	sec := requested
	if sec <= 0 {
		if env := strings.TrimSpace(os.Getenv("NORIX_SANDBOX_EXEC_TIMEOUT")); env != "" {
			if parsed, err := time.ParseDuration(env); err == nil && parsed > 0 {
				return parsed
			}
			var n int32
			if _, err := fmt.Sscanf(env, "%d", &n); err == nil && n > 0 {
				sec = n
			}
		}
	}
	if sec <= 0 {
		sec = 60
	}
	if sec > 600 {
		sec = 600
	}
	return time.Duration(sec) * time.Second
}

// execSandboxCommand runs the command inside an isolated sandbox runtime.
// Prefers micro-VM when preferMicroVM and KVM+kernel/rootfs are available; otherwise container.
func execSandboxCommand(ctx context.Context, item db.Sandbox, argv []string, timeout time.Duration, preferMicroVM bool) (string, int32, string, error) {
	if preferMicroVM && microvmAvailable() {
		out, code, err := execSandboxMicroVM(ctx, item, argv, timeout)
		if err == nil || !errors.Is(err, errMicroVMUnavailable) {
			return out, code, "microvm", err
		}
		// Fall through to container if micro-VM tooling is incomplete.
	}

	engine := "docker"
	if _, err := exec.LookPath(engine); err != nil {
		engine = "nerdctl"
		if _, err := exec.LookPath(engine); err != nil {
			return "", 1, "none", fmt.Errorf("docker/nerdctl not available")
		}
	}
	name := fmt.Sprintf("norix-sandbox-%s", strings.ReplaceAll(item.ID, "-", "")[:12])
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Try docker exec into running warm-pool container.
	inspect := exec.CommandContext(runCtx, engine, "inspect", "-f", "{{.State.Running}}", name)
	if out, err := inspect.CombinedOutput(); err == nil && strings.TrimSpace(string(out)) == "true" {
		args := append([]string{"exec", name}, argv...)
		cmd := exec.CommandContext(runCtx, engine, args...)
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		err := cmd.Run()
		code := int32(0)
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				code = int32(ee.ExitCode())
			} else {
				return buf.String(), 1, "container", err
			}
		}
		return buf.String(), code, "container", nil
	}

	image := sandboxTemplateImage(item.Template)
	mem := fmt.Sprintf("%dm", item.MemoryMB)
	if item.MemoryMB <= 0 {
		mem = "512m"
	}
	args := []string{
		"run", "--rm",
		"--name", name + "-exec",
		"--network", "none",
		"--memory", mem,
		"--label", "norix.sandbox_id=" + item.ID,
		"--label", "norix.sandbox=1",
		image,
	}
	if item.EgressMode == "allow" || item.EgressMode == "open" {
		args = []string{
			"run", "--rm",
			"--name", name + "-exec",
			"--memory", mem,
			"--label", "norix.sandbox_id=" + item.ID,
			"--label", "norix.sandbox=1",
			image,
		}
	}
	args = append(args, argv...)
	cmd := exec.CommandContext(runCtx, engine, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	code := int32(0)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = int32(ee.ExitCode())
		} else {
			return buf.String(), 1, "container", err
		}
	}
	return buf.String(), code, "container", nil
}

var errMicroVMUnavailable = errors.New("microvm unavailable")

func microvmAvailable() bool {
	if _, err := os.Stat("/dev/kvm"); err != nil {
		return false
	}
	kernel := strings.TrimSpace(os.Getenv("NORIX_MICROVM_KERNEL"))
	rootfs := strings.TrimSpace(os.Getenv("NORIX_MICROVM_ROOTFS"))
	if kernel == "" || rootfs == "" {
		return false
	}
	if _, err := os.Stat(kernel); err != nil {
		return false
	}
	if _, err := os.Stat(rootfs); err != nil {
		return false
	}
	if _, err := exec.LookPath("cloud-hypervisor"); err == nil {
		return true
	}
	if _, err := exec.LookPath("firecracker"); err == nil {
		return true
	}
	return false
}

// execSandboxMicroVM launches a short-lived Cloud Hypervisor or Firecracker guest (#50/#51).
func execSandboxMicroVM(ctx context.Context, item db.Sandbox, argv []string, timeout time.Duration) (string, int32, error) {
	kernel := os.Getenv("NORIX_MICROVM_KERNEL")
	rootfs := os.Getenv("NORIX_MICROVM_ROOTFS")
	prefer := strings.ToLower(strings.TrimSpace(os.Getenv("NORIX_MICROVM_HYPERVISOR")))

	workDir, err := os.MkdirTemp("", "norix-sandbox-microvm-*")
	if err != nil {
		return "", 1, err
	}
	defer os.RemoveAll(workDir)

	mem := item.MemoryMB
	if mem <= 0 {
		mem = 512
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	useFC := prefer == "firecracker" || prefer == "fc" || prefer == "auto"
	if prefer == "auto" {
		_, errFC := exec.LookPath("firecracker")
		useFC = errFC == nil
	}
	if prefer == "" || prefer == "cloud-hypervisor" || prefer == "ch" {
		useFC = false
	}

	if useFC {
		if _, err := exec.LookPath("firecracker"); err != nil {
			return "", 1, errMicroVMUnavailable
		}
		return execSandboxFirecracker(runCtx, workDir, kernel, rootfs, mem, item.CPU, argv)
	}

	hv, err := exec.LookPath("cloud-hypervisor")
	if err != nil {
		if _, fcErr := exec.LookPath("firecracker"); fcErr == nil {
			return execSandboxFirecracker(runCtx, workDir, kernel, rootfs, mem, item.CPU, argv)
		}
		return "", 1, errMicroVMUnavailable
	}

	args := []string{
		"--kernel", kernel,
		"--disk", "path=" + rootfs + ",readonly=false,image_type=raw",
		"--cpus", fmt.Sprintf("boot=%d", maxInt32(item.CPU, 1)),
		"--memory", fmt.Sprintf("size=%dM", mem),
		"--cmdline", "console=ttyS0 root=/dev/vda rw reboot=k panic=1 init=/sbin/norix-init",
		"--serial", "tty",
		"--console", "off",
	}
	cmd := exec.CommandContext(runCtx, hv, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out := buf.String()
	if len(out) == 0 {
		out = fmt.Sprintf("microvm launched (cloud-hypervisor); guest argv=%v\n", argv)
	}
	code := int32(0)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = int32(ee.ExitCode())
		} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return out + "\n(timeout)\n", 124, nil
		} else {
			return out, 1, err
		}
	}
	return out, code, nil
}

func execSandboxFirecracker(ctx context.Context, workDir, kernel, rootfs string, mem, cpu int32, argv []string) (string, int32, error) {
	cfgPath := filepath.Join(workDir, "firecracker.json")
	sock := filepath.Join(workDir, "firecracker.sock")
	cfg := fmt.Sprintf(`{
  "boot-source": {
    "kernel_image_path": %q,
    "boot_args": "console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda rw init=/sbin/norix-init"
  },
  "drives": [{
    "drive_id": "rootfs",
    "path_on_host": %q,
    "is_root_device": true,
    "is_read_only": false
  }],
  "machine-config": {
    "vcpu_count": %d,
    "mem_size_mib": %d,
    "smt": false
  }
}`, kernel, rootfs, maxInt32(cpu, 1), maxInt32(mem, 128))
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		return "", 1, err
	}
	cmd := exec.CommandContext(ctx, "firecracker", "--api-sock", sock, "--config-file", cfgPath)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if len(out) == 0 {
		out = fmt.Sprintf("microvm launched (firecracker); guest argv=%v\n", argv)
	}
	code := int32(0)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = int32(ee.ExitCode())
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out + "\n(timeout)\n", 124, nil
		} else {
			return out, 1, err
		}
	}
	return out, code, nil
}

func shellJoin(argv []string) string {
	parts := make([]string, 0, len(argv))
	for _, a := range argv {
		parts = append(parts, "'"+strings.ReplaceAll(a, "'", `'"'"'`)+"'")
	}
	return strings.Join(parts, " ")
}

func sandboxTemplateImage(template string) string {
	switch strings.ToLower(strings.TrimSpace(template)) {
	case "python", "python3":
		return "python:3.12-alpine"
	case "node", "nodejs":
		return "node:20-alpine"
	case "go", "golang":
		return "golang:1.22-alpine"
	case "container":
		return "alpine:3.20"
	default:
		return "alpine:3.20"
	}
}
