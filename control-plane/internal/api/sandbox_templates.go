package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
)

const (
	templateLogBytes = 64 << 10
	// What the program of a template can take to be ready.
	templateReadyTime = 5 * time.Minute
)

func sandboxTemplateToProto(t db.SandboxTemplate) *paasv1.SandboxTemplate {
	return &paasv1.SandboxTemplate{
		Id: t.ID, ProjectId: t.ProjectID, Name: t.Name, Version: t.Version, State: t.State, Message: t.Message, Base: t.Base, Steps: t.Steps,
		StartCommand: t.Start, ReadyCommand: t.Ready, Tier: t.Tier, Cpu: t.CPU, MemoryMb: t.MemoryMB, DiskMb: t.DiskMB, SizeBytes: t.SizeBytes,
		NodeName: t.NodeName, CreatedAt: t.CreatedAt.Unix(), Outside: t.Outside,
	}
}

// complete fills what a request did not say, from its template or its copy, and checks the rest. The first one is
// what the person asked for.
func (service SandboxService) complete(ctx context.Context, org string, asked db.Sandbox) (full, wanted db.Sandbox, err error) {
	// Only a build starts from an image, and it was looked at before.
	if asked.SnapshotID == "" && (asked.PreparedFor == "" || !strings.HasPrefix(asked.Template, db.SandboxImagePrefix)) {
		if asked.SnapshotID, err = db.FindSandboxTemplate(ctx, service.pool, org, asked.ProjectID, asked.Template); err != nil {
			return asked, wanted, err
		}
	}
	if asked, err = service.sizeOfSnapshot(ctx, org, asked); err != nil {
		return asked, wanted, err
	}
	if asked.Isolation == "" {
		if asked.Isolation, err = db.LeastSandboxIsolation(ctx, service.pool, org, asked.ProjectID); err != nil {
			return asked, wanted, err
		}
	}
	if !asked.Record && asked.PreparedFor == "" {
		if asked.Record, err = db.SandboxIsRecorded(ctx, service.pool, org, asked.ProjectID); err != nil {
			return asked, wanted, err
		}
	}
	wanted, err = db.NormalizeSandbox(asked)
	return asked, wanted, err
}

func (service SandboxService) BuildSandboxTemplate(ctx context.Context, request *paasv1.BuildSandboxTemplateRequest) (*paasv1.BuildSandboxTemplateResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org := identity.OrganizationID
	if request.GetKit() != "" {
		if err := withKit(request); err != nil {
			return nil, sandboxError("build a template", err)
		}
	}
	mode := request.GetEgressMode()
	if mode == "" && len(request.GetEgressAllow()) == 0 {
		mode = "open"
	}
	asked := db.Sandbox{
		ProjectID: request.GetProjectId(), Name: "build", Template: request.GetBase(), Isolation: request.GetIsolation(), CPU: request.GetCpu(), MemoryMB: request.GetMemoryMb(),
		DiskMB: request.GetDiskMb(), Env: request.GetEnv(), EgressMode: mode, EgressAllow: request.GetEgressAllow(), TTLSeconds: int32((db.TemplateTime + 5*time.Minute).Seconds()),
	}
	if err := enforceProjectQuota(ctx, service.pool, org, asked.ProjectID, db.QuotaDelta{AdditionalDiskGB: 1}); err != nil {
		return nil, err
	}
	if request.GetOutside() {
		if err := db.CheckSandboxStore(ctx, service.pool, org); err != nil {
			return nil, sandboxError("build a template", err)
		}
	}
	// What is wrong in the request is an answer, and not a build that failed.
	asked.PreparedFor = "build" // Nothing is created yet.
	_, wanted, err := service.complete(ctx, org, asked)
	asked.PreparedFor = ""
	if err == nil {
		err = service.checkPolicy(ctx, identity, wanted)
	}
	if err == nil {
		err = db.CheckSandboxVariables(asked.Env)
	}
	var made db.SandboxTemplate
	if err == nil {
		made, err = db.AddSandboxTemplate(ctx, service.pool, org, db.SandboxTemplate{
			ProjectID: asked.ProjectID, Name: request.GetName(), Base: request.GetBase(), Steps: request.GetSteps(), Start: request.GetStartCommand(), Ready: request.GetReadyCommand(), Outside: request.GetOutside(),
		})
	}
	if err != nil {
		return nil, sandboxError("build a template", err)
	}
	asked.Name, asked.PreparedFor = "build-"+strings.ToLower(rand.Text()), made.ID
	service.audit(ctx, identity, "template_built", db.Sandbox{ID: made.ID, Name: made.Label(), ProjectID: made.ProjectID}, nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), db.TemplateTime)
		defer cancel()
		snapshot, err := service.buildTemplate(ctx, identity, made, asked)
		failed := ""
		if err != nil {
			failed = err.Error()
			if errors.Is(err, context.DeadlineExceeded) {
				failed = fmt.Sprintf("it took more than %d minutes", int(db.TemplateTime.Minutes()))
			}
		}
		if err := db.EndSandboxTemplate(context.WithoutCancel(ctx), service.pool, org, made.ID, snapshot, failed); err != nil {
			slog.Warn("the end of a template", "template", made.Label(), "error", err) // cleanTemplates.
		}
		service.fillPools(context.WithoutCancel(ctx), org)
		service.spreadTemplate(context.WithoutCancel(ctx), org, made.ID)
	}()
	return &paasv1.BuildSandboxTemplateResponse{Template: sandboxTemplateToProto(made)}, nil
}

// templateLog keeps the end of the output of a build, and saves it once in a second.
type templateLog struct {
	text  []byte
	saved time.Time
	save  func(string)
}

func (l *templateLog) add(data []byte) {
	l.text = append(l.text, data...)
	if extra := len(l.text) - templateLogBytes; extra > 0 {
		l.text = append([]byte(nil), l.text[extra:]...)
	}
	if time.Since(l.saved) > time.Second {
		l.flush()
	}
}

func (l *templateLog) flush() {
	l.saved = time.Now()
	l.save(strings.ReplaceAll(strings.ToValidUTF8(string(l.text), "\uFFFD"), "\x00", ""))
}

// buildTemplate prepares a sandbox, copies it and destroys it.
func (service SandboxService) buildTemplate(ctx context.Context, identity auth.SessionIdentity, t db.SandboxTemplate, asked db.Sandbox) (snapshotID string, err error) {
	org := identity.OrganizationID
	log := &templateLog{save: func(text string) {
		if err := db.LogSandboxTemplate(context.WithoutCancel(ctx), service.pool, org, t.ID, text); err != nil {
			slog.Warn("the output of a template", "template", t.Label(), "error", err)
		}
	}}
	defer log.flush()
	item, err := service.create(ctx, identity, asked, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = service.destroy(context.WithoutCancel(ctx), org, item.ID) }()
	if t.Start != "" && item.Tier != db.SandboxTierMicroVM {
		return "", db.SandboxProblemf(db.SandboxUnsupported, "only a micro-VM can keep a program that is already running, and this one has %s: ask for the isolation require-microvm, or leave the start command out", item.Tier)
	}
	run := func(command string, quiet bool) (int32, error) {
		stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "exec", Command: []string{"sh", "-c", command}})
		if err != nil {
			return 0, err
		}
		defer stream.Close()
		_ = stream.End()
		for {
			chunk, err := stream.Next(ctx)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return 0, sandboxStreamError(err)
			}
			if !quiet {
				log.add(chunk.Data)
			}
		}
		outcome, err := stream.Outcome(ctx)
		return outcome.Code, err
	}
	for i, step := range t.Steps {
		log.add([]byte("$ " + step + "\n"))
		code, err := run(step, false)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", db.SandboxProblemf(db.SandboxStart, "the command %d ended with the code %d", i+1, code)
		}
	}
	if t.Start != "" {
		log.add([]byte("$ " + t.Start + " &\n"))
		random := make([]byte, 16)
		_, _ = rand.Read(random)
		stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "exec", Session: hex.EncodeToString(random), Background: true, Logged: true, Command: []string{"sh", "-c", "exec " + t.Start}})
		if err != nil {
			return "", err
		}
		_, err = stream.Next(ctx)
		stream.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return "", sandboxStreamError(err)
		}
	}
	for limit := time.Now().Add(templateReadyTime); t.Ready != ""; {
		code, err := run(t.Ready, true)
		if err != nil {
			return "", err
		}
		if code == 0 {
			break
		}
		if time.Now().After(limit) {
			return "", db.SandboxProblemf(db.SandboxStart, "the program was not ready after %d minutes: %s ended with the code %d", int(templateReadyTime.Minutes()), t.Ready, code)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	made, err := service.copySandbox(ctx, org, item, "template "+t.Label(), item.Tier == db.SandboxTierMicroVM, true, 0)
	if err == nil && t.Outside {
		log.add([]byte("sending it outside of the node\n"))
		if err = service.storeSnapshot(ctx, org, made); err != nil {
			err = db.SandboxProblemf(db.SandboxStart, "it could not be sent outside of the node: %v", err)
		}
	}
	return made.ID, err
}

func (service SandboxService) GetSandboxTemplate(ctx context.Context, request *paasv1.GetSandboxTemplateRequest) (*paasv1.GetSandboxTemplateResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	found, err := db.GetSandboxTemplate(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("get a template", err)
	}
	out := sandboxTemplateToProto(found)
	out.Log, out.Env = found.Log, found.Env
	return &paasv1.GetSandboxTemplateResponse{Template: out}, nil
}

func (service SandboxService) ListSandboxTemplates(ctx context.Context, request *paasv1.ListSandboxTemplatesRequest) (*paasv1.ListSandboxTemplatesResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxTemplates(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the templates", err)
	}
	out := &paasv1.ListSandboxTemplatesResponse{}
	for _, item := range items {
		out.Templates = append(out.Templates, sandboxTemplateToProto(item))
	}
	return out, nil
}

func (service SandboxService) DeleteSandboxTemplate(ctx context.Context, request *paasv1.DeleteSandboxTemplateRequest) (*paasv1.DeleteSandboxTemplateResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.DeleteSandboxTemplate(ctx, service.pool, identity.OrganizationID, request.GetProjectId(), request.GetName(), request.GetVersion()); err != nil {
		return nil, sandboxError("delete a template", err)
	}
	service.audit(ctx, identity, "template_deleted", db.Sandbox{ID: request.GetProjectId(), Name: request.GetName()}, nil)
	return &paasv1.DeleteSandboxTemplateResponse{}, nil
}

// fillPools makes what is missing in the pools of an organization. The panel also does it every 30 seconds.
func (service SandboxService) fillPools(ctx context.Context, org string) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	nodes, err := db.FillSandboxPools(ctx, service.pool, org, sandboxhub.Default.Nodes())
	if err != nil {
		slog.Warn("the sandboxes that are kept ready", "org", org, "error", err)
	}
	for _, node := range nodes {
		tellSandboxNode(ctx, service.pool, org, node)
	}
}

func (service SandboxService) SetSandboxPool(ctx context.Context, request *paasv1.SetSandboxPoolRequest) (*paasv1.SetSandboxPoolResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	org, asked := identity.OrganizationID, request.GetPool()
	template := strings.TrimSpace(asked.GetTemplate())
	if template == "" {
		template = "blank"
	}
	like := db.Sandbox{ProjectID: asked.GetProjectId(), Name: "ready", Template: template, Isolation: asked.GetIsolation(), CPU: asked.GetCpu(), MemoryMB: asked.GetMemoryMb(), DiskMB: asked.GetDiskMb()}
	if err := enforceProjectQuota(ctx, service.pool, org, like.ProjectID, db.QuotaDelta{}); err != nil {
		return nil, err
	}
	_, wanted, err := service.complete(ctx, org, like)
	if err == nil && asked.GetSize() > 0 {
		err = service.checkPolicy(ctx, identity, wanted)
	}
	if err == nil {
		err = db.SetSandboxPool(ctx, service.pool, org, wanted, template, asked.GetSize())
	}
	if err != nil {
		return nil, sandboxError("keep sandboxes ready", err)
	}
	service.audit(ctx, identity, "pool", db.Sandbox{ID: like.ProjectID, Name: template}, map[string]string{"size": fmt.Sprint(asked.GetSize())})
	service.fillPools(context.WithoutCancel(ctx), org)
	return &paasv1.SetSandboxPoolResponse{Pool: &paasv1.SandboxPool{
		ProjectId: wanted.ProjectID, Template: template, Isolation: wanted.Isolation, Cpu: wanted.CPU, MemoryMb: wanted.MemoryMB, DiskMb: wanted.DiskMB, Size: asked.GetSize(),
	}}, nil
}

func (service SandboxService) ListSandboxPools(ctx context.Context, request *paasv1.ListSandboxPoolsRequest) (*paasv1.ListSandboxPoolsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	items, err := db.ListSandboxPools(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the pools", err)
	}
	out := &paasv1.ListSandboxPoolsResponse{}
	for _, it := range items {
		out.Pools = append(out.Pools, &paasv1.SandboxPool{
			ProjectId: it.ProjectID, Template: it.Template, Isolation: it.Isolation, Cpu: it.CPU, MemoryMb: it.MemoryMB, DiskMb: it.DiskMB,
			Size: it.Size, Ready: it.Ready, Message: it.Message, Hits: it.Hits, Misses: it.Misses,
		})
	}
	return out, nil
}
