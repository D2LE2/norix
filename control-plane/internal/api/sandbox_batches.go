package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The same work many times (#494): what people ask, and the worker that does it in the panel that leads.

const (
	runOutput   = 64 << 10         // What is kept of each output: its end.
	runMoreTime = 20 * time.Minute // For its files, and for a person that has to accept its command.
	runTick     = 2 * time.Second
)

// runsSoon makes the worker of this process look now.
var runsSoon = make(chan struct{}, 1)

func wakeSandboxRuns() {
	select {
	case runsSoon <- struct{}{}:
	default:
	}
}

func unixOrZero(at *time.Time) int64 {
	if at == nil {
		return 0
	}
	return at.Unix()
}

func batchToProto(b db.SandboxBatch) *paasv1.SandboxBatch {
	s := b.Summary
	return &paasv1.SandboxBatch{
		Id: b.ID, ProjectId: b.ProjectID, Name: b.Name, Template: b.Template, Command: b.Command, Artifacts: b.Artifacts,
		MaxConcurrency: b.MaxConcurrency, Attempts: b.Attempts, TimeoutSeconds: b.TimeoutSeconds,
		CreatedAt: b.CreatedAt.Unix(), FinishedAt: unixOrZero(b.FinishedAt), CancelledAt: unixOrZero(b.CancelledAt),
		Summary: &paasv1.SandboxBatchSummary{
			Total: s.Total, Waiting: s.Waiting, Running: s.Running, Succeeded: s.Succeeded, Failed: s.Failed, Timeout: s.Timeout, Cancelled: s.Cancelled,
			TotalMs: s.TotalMS, AverageMs: s.AverageMS, WaitingFor: s.WaitingFor,
		},
	}
}

func runToProto(r db.SandboxRun) *paasv1.SandboxRun {
	out := &paasv1.SandboxRun{
		Id: r.ID, BatchId: r.BatchID, Position: r.Position, Name: r.Name, State: r.State, Attempt: r.Attempt, ExitCode: r.ExitCode,
		Stdout: r.Stdout, Stderr: r.Stderr, OutputCut: r.Cut, Message: r.Message, SandboxId: r.SandboxID, ArtifactsBytes: r.ArtifactsBytes,
		DeliveryId: r.DeliveryID, ResultState: r.ResultState, ResultError: r.ResultError,
	}
	if r.StartedAt != nil {
		out.StartedAtMs = r.StartedAt.UnixMilli()
	}
	if r.FinishedAt != nil {
		out.FinishedAtMs = r.FinishedAt.UnixMilli()
	}
	return out
}

// checkRepeated looks now at what would be wrong in every sandbox of a batch, and returns how to save it.
func (service SandboxService) checkRepeated(ctx context.Context, identity auth.SessionIdentity, request *paasv1.CreateSandboxRequest) (saved []byte, template string, err error) {
	if request == nil {
		request = &paasv1.CreateSandboxRequest{}
	}
	request = proto.CloneOf(request)
	if request.GetName() != "" || request.GetSessionId() != "" || request.GetTtlSeconds() != 0 || len(request.GetVolumes()) > 0 {
		return nil, "", db.SandboxProblemf(db.SandboxInvalid, "these sandboxes have no name, time, session or volumes of their own: each one ends with its command")
	}
	request.DoNotAsk, request.Name = true, "batch" // Nobody is there to answer.
	asked, err := service.askedSandbox(ctx, identity.OrganizationID, request, true)
	if err != nil {
		return nil, "", err
	}
	if _, asked, err = service.complete(ctx, identity.OrganizationID, asked); err == nil {
		err = service.checkPolicy(ctx, identity, asked)
	}
	if err == nil {
		err = db.CheckSandboxVariables(asked.Env, request.GetSecrets())
	}
	if err != nil {
		return nil, "", err
	}
	saved, err = protojson.Marshal(request)
	return saved, asked.Template, err
}

func (service SandboxService) CreateSandboxBatch(ctx context.Context, request *paasv1.CreateSandboxBatchRequest) (*paasv1.CreateSandboxBatchResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	saved, template, err := service.checkRepeated(ctx, identity, request.GetSandbox())
	if err != nil {
		return nil, sandboxError("create a batch", err)
	}
	items := make([]db.SandboxRun, len(request.GetItems()))
	for i, item := range request.GetItems() {
		items[i] = db.SandboxRun{Name: item.GetName(), Command: item.GetCommand(), Input: item.GetInput(), Env: item.GetEnv()}
	}
	made, err := db.CreateSandboxBatch(ctx, service.pool, identity.OrganizationID, db.SandboxBatch{
		ProjectID: request.GetSandbox().GetProjectId(), Name: request.GetName(), Template: template, Command: request.GetCommand(), Artifacts: request.GetArtifacts(),
		MaxConcurrency: request.GetMaxConcurrency(), Attempts: request.GetAttempts(), TimeoutSeconds: request.GetTimeoutSeconds(),
	}, items, saved, actorOf(identity))
	if err != nil {
		return nil, sandboxError("create a batch", err)
	}
	wakeSandboxRuns()
	return &paasv1.CreateSandboxBatchResponse{Batch: batchToProto(made)}, nil
}

func (service SandboxService) ListSandboxBatches(ctx context.Context, request *paasv1.ListSandboxBatchesRequest) (*paasv1.ListSandboxBatchesResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	all, err := db.ListSandboxBatches(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the batches", err)
	}
	out := &paasv1.ListSandboxBatchesResponse{}
	for _, one := range all {
		out.Batches = append(out.Batches, batchToProto(one))
	}
	return out, nil
}

func (service SandboxService) GetSandboxBatch(ctx context.Context, request *paasv1.GetSandboxBatchRequest) (*paasv1.GetSandboxBatchResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	found, err := db.GetSandboxBatch(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("get a batch", err)
	}
	return &paasv1.GetSandboxBatchResponse{Batch: batchToProto(found)}, nil
}

// ListSandboxRuns has what the commands wrote, so it is for the ones who can run commands.
func (service SandboxService) ListSandboxRuns(ctx context.Context, request *paasv1.ListSandboxRunsRequest) (*paasv1.ListSandboxRunsResponse, error) {
	identity, err := service.reader(ctx)
	if err == nil {
		err = requireMutator(identity)
	}
	if err != nil {
		return nil, err
	}
	runs, err := db.ListSandboxRuns(ctx, service.pool, identity.OrganizationID, db.RunsAsked{
		BatchID: request.GetBatchId(), TriggerID: request.GetTriggerId(), After: request.GetAfter(), Limit: request.GetLimit(), State: request.GetState(), Newest: request.GetNewestFirst(),
	})
	if err != nil {
		return nil, sandboxError("list the results", err)
	}
	out := &paasv1.ListSandboxRunsResponse{}
	for _, one := range runs {
		out.Runs = append(out.Runs, runToProto(one))
	}
	return out, nil
}

func (service SandboxService) CancelSandboxBatch(ctx context.Context, request *paasv1.CancelSandboxBatchRequest) (*paasv1.CancelSandboxBatchResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	found, sandboxes, err := db.CancelSandboxBatch(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity))
	if err != nil {
		return nil, sandboxError("cancel a batch", err)
	}
	service.destroyAll(ctx, identity.OrganizationID, sandboxes)
	return &paasv1.CancelSandboxBatchResponse{Batch: batchToProto(found)}, nil
}

// destroyAll is for the sandboxes of what somebody stopped.
func (service SandboxService) destroyAll(ctx context.Context, org string, ids []string) {
	for _, id := range ids {
		if err := service.destroy(context.WithoutCancel(ctx), org, id); err != nil {
			slog.Warn("a sandbox stays until its time ends", "sandbox", id, "error", err)
		}
	}
}

func (service SandboxService) DeleteSandboxBatch(ctx context.Context, request *paasv1.DeleteSandboxBatchRequest) (*paasv1.DeleteSandboxBatchResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.DeleteSandboxBatch(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, sandboxError("delete a batch", err)
	}
	return &paasv1.DeleteSandboxBatchResponse{}, nil
}

// SandboxRunFilesHandler is GET /api/sandbox-runs/{runID}/artifacts.
func SandboxRunFilesHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		identity, status, err := shellPerson(r.Context(), systemPool, bearerFromRequest(r))
		if err != nil {
			writeSandboxError(w, status, connect.CodePermissionDenied.String(), err.Error())
			return
		}
		content, _, err := db.OpenRunFiles(r.Context(), appPool, identity.OrganizationID, r.PathValue("runID"))
		if err != nil {
			sandboxHTTPError(w, err)
			return
		}
		defer content.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", `attachment; filename="artifacts.tar.gz"`)
		if _, err := io.Copy(w, content); err != nil {
			panic(http.ErrAbortHandler) // Or half of the file would look like all of it.
		}
	}
}

// runWorker is what this panel runs now.
type runWorker struct {
	service SandboxService
	system  *pgxpool.Pool
	mu      sync.Mutex
	mine    map[db.RunTicket]context.CancelFunc
	sending sync.Mutex // The results of the triggers.
}

// RunSandboxBatches runs batches and triggers until ctx ends: only in the panel that leads.
func RunSandboxBatches(ctx context.Context, appPool, systemPool *pgxpool.Pool) {
	worker := &runWorker{service: NewSandboxService(appPool), system: systemPool, mine: map[db.RunTicket]context.CancelFunc{}}
	go readQueues(ctx, appPool, systemPool)
	tick := time.NewTicker(runTick)
	defer tick.Stop()
	var kept, cleaned time.Time
	for {
		if err := worker.step(ctx, &kept); err != nil && ctx.Err() == nil {
			slog.Error("batches of sandboxes", "error", err)
		}
		if time.Since(cleaned) > time.Hour {
			cleaned = time.Now()
			if err := db.CleanSandboxBatches(ctx, systemPool); err != nil && ctx.Err() == nil {
				slog.Error("old batches of sandboxes", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-runsSoon:
		}
	}
}

func (w *runWorker) step(ctx context.Context, kept *time.Time) error {
	if time.Since(*kept) > 15*time.Second {
		*kept = time.Now()
		w.mu.Lock()
		mine := slices.Collect(maps.Keys(w.mine))
		w.mu.Unlock()
		gone, err := db.KeepSandboxRuns(ctx, w.system, mine)
		if err != nil {
			return err
		}
		for _, ticket := range gone {
			w.mu.Lock()
			if stop := w.mine[ticket]; stop != nil {
				stop()
			}
			w.mu.Unlock()
		}
		lost, err := db.LostSandboxRuns(ctx, w.system)
		if err != nil {
			return err
		}
		for _, ticket := range lost {
			if ticket.SandboxID != "" {
				if err := w.service.destroy(ctx, ticket.OrganizationID, ticket.SandboxID); err != nil && !errors.Is(err, db.ErrSandboxNotFound) {
					slog.Warn("the sandbox of a batch stays until its time ends", "sandbox", ticket.SandboxID, "error", err)
				}
			}
			if err := db.WaitSandboxRun(ctx, w.service.pool, ticket, "the panel stopped while it was running: it starts again", 0); err != nil {
				return err
			}
		}
	}
	batches, triggers, results, err := db.SandboxWorkDue(ctx, w.system)
	if err != nil {
		return err
	}
	if triggers {
		if err := db.FireDueTriggers(ctx, w.system, w.service.pool); err != nil {
			return err
		}
	}
	if results && w.sending.TryLock() {
		go func() {
			defer w.sending.Unlock()
			w.sendResults(ctx)
		}()
	}
	if !batches && !triggers {
		return nil
	}
	tickets, err := db.TakeSandboxRuns(ctx, w.system)
	if err != nil {
		return err
	}
	for _, ticket := range tickets {
		ticket.SandboxID = ""
		runCtx, stop := context.WithCancel(ctx)
		w.mu.Lock()
		w.mine[ticket] = stop
		w.mu.Unlock()
		go func() {
			defer func() {
				stop()
				w.mu.Lock()
				delete(w.mine, ticket)
				w.mu.Unlock()
				wakeSandboxRuns()
			}()
			w.run(runCtx, ticket)
		}()
	}
	return nil
}

// waitsFor says that the sandbox could start later as it is.
func waitsFor(err error) bool {
	reason := db.SandboxReason(0)
	var problem *db.SandboxProblem
	var answer *connect.Error
	if errors.As(err, &problem) {
		reason = problem.Reason
	} else if errors.As(err, &answer) {
		for _, detail := range answer.Details() {
			if value, err := connectproto.UnmarshalErrorDetail(detail); err == nil {
				if said, ok := value.(*paasv1.SandboxError); ok {
					reason = db.SandboxReason(said.GetReason())
				}
			}
		}
	}
	return reason == db.SandboxQuota || reason == db.SandboxNoNode || reason == db.SandboxNodeOffline
}

func problemText(err error) string {
	var answer *connect.Error
	if errors.As(err, &answer) {
		return answer.Message()
	}
	var problem *db.SandboxProblem
	if errors.As(err, &problem) {
		return problem.Message
	}
	slog.Error("an item of a batch", "error", err)
	return "Norix could not run it: its log has the reason"
}

func (w *runWorker) run(ctx context.Context, ticket db.RunTicket) {
	service, pool, org := w.service, w.service.pool, ticket.OrganizationID
	later := context.WithoutCancel(ctx)
	fail := func(err error, attempts int32) {
		if ctx.Err() != nil { // Cancelled, or another panel leads now: whoever has it says how it ends.
			return
		}
		if err := db.EndSandboxRun(later, pool, ticket, attempts, db.SandboxRun{State: db.RunFailed, ExitCode: -1, Message: cleanRun(problemText(err), nil)}, nil); err != nil {
			slog.Error("save an item of a batch", "error", err)
		}
	}
	item, batch, saved, email, role, err := db.RunOfBatch(ctx, pool, ticket)
	if err != nil {
		fail(err, 0)
		return
	}
	identity := auth.SessionIdentity{UserID: batch.CreatedBy, OrganizationID: org, Email: email, Role: role}
	if err := requireMutator(identity); err != nil {
		fail(db.SandboxProblemf(db.SandboxPolicyRefuses, "the person who made this cannot use sandboxes any more"), 0)
		return
	}
	ctx = contextWithSession(ctx, identity)
	request := &paasv1.CreateSandboxRequest{}
	if err := protojson.Unmarshal([]byte(saved), request); err != nil {
		fail(err, 0)
		return
	}
	limit := time.Duration(batch.TimeoutSeconds) * time.Second
	request.Name = fmt.Sprintf("run-%s-%d", ticket.RunID[:13], ticket.Attempt)
	request.TtlSeconds = int32((limit + runMoreTime).Seconds())
	box, err := service.createAsked(ctx, identity, request, true)
	if err != nil {
		if waitsFor(err) && ctx.Err() == nil {
			if err := db.WaitSandboxRun(later, pool, ticket, problemText(err), 10*time.Second); err != nil {
				slog.Error("an item of a batch waits", "error", err)
			}
			return
		}
		fail(err, batch.Attempts)
		return
	}
	defer func() {
		if err := service.destroy(later, org, box.ID); err != nil && !errors.Is(err, db.ErrSandboxNotFound) {
			slog.Warn("the sandbox of a batch stays until its time ends", "sandbox", box.ID, "error", err)
		}
	}()
	if ours, err := db.SetRunSandbox(ctx, pool, ticket, box.ID); err != nil || !ours {
		if err != nil {
			fail(err, batch.Attempts)
		}
		return
	}
	command := item.Command
	if len(command) == 0 {
		command = batch.Command
	}
	env := map[string]string{"NORIX_ITEM": item.Name, "NORIX_BATCH_ID": batch.ID, "NORIX_ATTEMPT": fmt.Sprint(ticket.Attempt)}
	if item.DeliveryID != "" {
		delete(env, "NORIX_BATCH_ID")
	}
	maps.Copy(env, item.Env)
	end, err := service.runToEnd(ctx, box, command, env, item.Input, limit)
	if err != nil {
		fail(err, batch.Attempts)
		return
	}
	secrets := slices.Collect(maps.Values(request.GetSecrets()))
	end.Stdout, end.Stderr = cleanRun(end.Stdout, secrets), cleanRun(end.Stderr, secrets)
	var files *db.RunFiles
	if len(batch.Artifacts) > 0 {
		var problem error
		if files, problem = service.keepRunFiles(ctx, ticket, box, batch.Artifacts); problem != nil {
			end.Message = strings.TrimSpace(end.Message + " Its files were not kept: " + cleanRun(problemText(problem), nil))
		}
	}
	if ctx.Err() == nil {
		if err := db.EndSandboxRun(later, pool, ticket, batch.Attempts, end, files); err != nil {
			slog.Error("save an item of a batch", "error", err)
		}
	}
}

// tail keeps the end of what a command writes, and some more to find the secrets in it.
type tail struct {
	data []byte
	cut  bool
}

func (t *tail) add(data []byte) {
	t.data = append(t.data, data...)
	if len(t.data) > 4*runOutput {
		t.data = slices.Clone(t.data[len(t.data)-2*runOutput:])
		t.cut = true
	}
}

// cleanRun is the text that is saved: without secrets, and not longer than what is kept.
func cleanRun(text string, secrets []string) string {
	for _, secret := range secrets {
		if len(secret) >= 6 { // A shorter one is in any text.
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	if len(text) > runOutput {
		text = text[len(text)-runOutput:]
	}
	return strings.ReplaceAll(strings.ToValidUTF8(text, "\uFFFD"), "\x00", "")
}

func (service SandboxService) runToEnd(ctx context.Context, box db.Sandbox, command []string, env map[string]string, input []byte, limit time.Duration) (end db.SandboxRun, err error) {
	if err := service.holdCommand(ctx, box, command, "", command, env, input); err != nil {
		return end, err
	}
	stream, err := openSandbox(ctx, service.pool, box, sandboxOperation{Op: "exec", Logged: true, Command: command, Env: env, TimeoutSeconds: int32(limit.Seconds())})
	if err != nil {
		return end, err
	}
	defer stream.Close()
	go func() {
		if stream.Send(ctx, input) == nil {
			_ = stream.End()
		}
	}()
	var stdout, stderr tail
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return end, sandboxStreamError(err)
		}
		if chunk.Channel == sandboxhub.Stderr {
			stderr.add(chunk.Data)
		} else {
			stdout.add(chunk.Data)
		}
	}
	outcome, err := stream.Outcome(ctx)
	if err != nil {
		return end, err
	}
	service.saveCommand(ctx, box, command, outcome)
	end = db.SandboxRun{
		State: db.RunSucceeded, ExitCode: outcome.Code, Stdout: string(stdout.data), Stderr: string(stderr.data),
		Cut: stdout.cut || stderr.cut || len(stdout.data) > runOutput || len(stderr.data) > runOutput,
	}
	if outcome.TimedOut {
		end.State, end.Message = db.RunTimeout, fmt.Sprintf("it did not end in %d seconds", int(limit.Seconds()))
	} else if outcome.Code != 0 {
		end.State, end.Message = db.RunFailed, fmt.Sprintf("the command ended with %d", outcome.Code)
	}
	return end, nil
}

const runFilesScript = `cd / || exit 1
for p; do shift; if [ -e ".$p" ] || [ -L ".$p" ]; then set -- "$@" ".$p"; fi; done
[ $# -gt 0 ] || exit 44
exec tar -czf - "$@"`

// keepRunFiles sends them from the sandbox to the S3 of Backups. They wait in a file, because S3 asks for the size.
func (service SandboxService) keepRunFiles(ctx context.Context, ticket db.RunTicket, box db.Sandbox, paths []string) (*db.RunFiles, error) {
	file, err := os.CreateTemp("", "norix-run-*.tar.gz")
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
	operation := sandboxScript(runFilesScript, paths...)
	operation.TimeoutSeconds = 300
	stream, err := openSandbox(ctx, service.pool, box, operation)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	_ = stream.End()
	size, stderr := int64(0), []byte(nil)
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, sandboxStreamError(err)
		}
		if chunk.Channel == sandboxhub.Stderr {
			stderr = append(stderr, chunk.Data[:min(len(chunk.Data), max(500-len(stderr), 0))]...)
			continue
		}
		if size += int64(len(chunk.Data)); size > db.MaxRunArtifacts {
			return nil, db.SandboxProblemf(db.SandboxFileError, "they have more than %d MiB", db.MaxRunArtifacts>>20)
		}
		if _, err := file.Write(chunk.Data); err != nil {
			return nil, err
		}
	}
	outcome, err := stream.Outcome(ctx)
	switch {
	case err != nil:
		return nil, err
	case outcome.Code == sandboxMissing:
		return nil, db.SandboxProblemf(db.SandboxFileError, "the command did not leave any")
	case outcome.Code != 0:
		return nil, db.SandboxProblemf(db.SandboxFileError, "tar could not read them: %s", sandboxText(stderr))
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return db.SaveRunFiles(ctx, service.pool, ticket, file, size)
}
