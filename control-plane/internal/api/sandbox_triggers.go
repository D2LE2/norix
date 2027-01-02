package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"

	"github.com/jackc/pgx/v5/pgxpool"
)

// What starts a sandbox alone (#495): a signed webhook, a time or a message of a queue (sandbox_queues.go).

func triggerToProto(t db.SandboxTrigger) *paasv1.SandboxTrigger {
	batch := batchToProto(t.Batch)
	out := &paasv1.SandboxTrigger{
		Id: t.ID, ProjectId: t.ProjectID, Name: t.Name, Kind: t.Kind, Paused: t.Paused, Template: batch.Template, Command: batch.Command,
		MaxConcurrency: batch.MaxConcurrency, Attempts: batch.Attempts, TimeoutSeconds: batch.TimeoutSeconds, Artifacts: batch.Artifacts,
		Variables: t.Variables, Events: t.Events, Schedule: t.Schedule, TimeZone: t.TimeZone, NextAt: unixOrZero(t.NextAt),
		QueueAddress: t.QueueAddress, QueueStream: t.QueueStream, QueueSubject: t.QueueSubject, ResultUrl: t.ResultURL,
		LastAt: unixOrZero(t.LastAt), LastError: t.LastError, CreatedAt: t.CreatedAt.Unix(), Summary: batch.Summary,
	}
	if t.Kind == db.TriggerWebhook {
		out.Path = "/hooks/sandbox/" + t.ID
	}
	return out
}

func (service SandboxService) CreateSandboxTrigger(ctx context.Context, request *paasv1.CreateSandboxTriggerRequest) (*paasv1.CreateSandboxTriggerResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	trigger := db.SandboxTrigger{Name: request.GetName(), Variables: request.GetVariables(), ResultURL: strings.TrimSpace(request.GetResultUrl())}
	kinds, queueKey := 0, ""
	if it := request.GetWebhook(); it != nil {
		kinds, trigger.Kind, trigger.Events = kinds+1, db.TriggerWebhook, it.GetEvents()
	}
	if it := request.GetCron(); it != nil {
		kinds, trigger.Kind, trigger.Schedule, trigger.TimeZone = kinds+1, db.TriggerCron, it.GetSchedule(), it.GetTimeZone()
	}
	if it := request.GetNats(); it != nil {
		kinds, trigger.Kind, queueKey = kinds+1, db.TriggerNats, strings.TrimSpace(it.GetCredentials())
		trigger.QueueAddress, trigger.QueueStream, trigger.QueueSubject = strings.TrimSpace(it.GetAddress()), it.GetStream(), it.GetSubject()
		err = checkQueueAddress(trigger.QueueAddress)
	}
	if err == nil && kinds != 1 {
		err = db.SandboxProblemf(db.SandboxInvalid, "choose one: a webhook, a time or a queue")
	}
	if err == nil && trigger.ResultURL != "" {
		if urlErr := gitssrf.PolicyFromEnv().ValidateWebhookURL(trigger.ResultURL); urlErr != nil {
			err = db.SandboxProblemf(db.SandboxInvalid, "the address of the results cannot be used: %v", urlErr)
		}
	}
	var saved []byte
	if err == nil {
		saved, trigger.Batch.Template, err = service.checkRepeated(ctx, identity, request.GetSandbox())
	}
	if err != nil {
		return nil, sandboxError("create a trigger", err)
	}
	trigger.Batch.ProjectID, trigger.Batch.Command, trigger.Batch.Artifacts = request.GetSandbox().GetProjectId(), request.GetCommand(), request.GetArtifacts()
	trigger.Batch.MaxConcurrency, trigger.Batch.Attempts, trigger.Batch.TimeoutSeconds = request.GetMaxConcurrency(), request.GetAttempts(), request.GetTimeoutSeconds()
	made, secrets, err := db.CreateSandboxTrigger(ctx, service.pool, identity.OrganizationID, trigger, saved, queueKey, actorOf(identity))
	if err != nil {
		return nil, sandboxError("create a trigger", err)
	}
	return &paasv1.CreateSandboxTriggerResponse{Trigger: triggerToProto(made), Secret: secrets.Delivery, ResultSecret: secrets.Result}, nil
}

func (service SandboxService) ListSandboxTriggers(ctx context.Context, request *paasv1.ListSandboxTriggersRequest) (*paasv1.ListSandboxTriggersResponse, error) {
	identity, err := service.reader(ctx)
	if err != nil {
		return nil, err
	}
	all, err := db.ListSandboxTriggers(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, sandboxError("list the triggers", err)
	}
	out := &paasv1.ListSandboxTriggersResponse{}
	for _, one := range all {
		if identity.ReadOnly || requireMutator(identity) != nil {
			one.ResultURL = "" // It can have a key inside.
		}
		out.Triggers = append(out.Triggers, triggerToProto(one))
	}
	return out, nil
}

func (service SandboxService) PauseSandboxTrigger(ctx context.Context, request *paasv1.PauseSandboxTriggerRequest) (*paasv1.PauseSandboxTriggerResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	found, err := db.PauseSandboxTrigger(ctx, service.pool, identity.OrganizationID, request.GetId(), request.GetPaused(), actorOf(identity))
	if err != nil {
		return nil, sandboxError("pause a trigger", err)
	}
	return &paasv1.PauseSandboxTriggerResponse{Trigger: triggerToProto(found)}, nil
}

func (service SandboxService) RenewSandboxTriggerSecrets(ctx context.Context, request *paasv1.RenewSandboxTriggerSecretsRequest) (*paasv1.RenewSandboxTriggerSecretsResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	secrets, err := db.RenewTriggerSecrets(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity))
	if err != nil {
		return nil, sandboxError("make new secrets", err)
	}
	return &paasv1.RenewSandboxTriggerSecretsResponse{Secret: secrets.Delivery, ResultSecret: secrets.Result}, nil
}

func (service SandboxService) FireSandboxTrigger(ctx context.Context, request *paasv1.FireSandboxTriggerRequest) (*paasv1.FireSandboxTriggerResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	id, _, err := db.Deliver(ctx, service.pool, identity.OrganizationID, request.GetId(), db.Delivery{ID: "person:" + rand.Text(), Input: request.GetInput()})
	if errors.Is(err, db.ErrTriggerPaused) || errors.Is(err, db.ErrTriggerFull) {
		err = db.SandboxProblemf(db.SandboxNotRunning, "%v", err)
	}
	if err != nil {
		return nil, sandboxError("run a trigger", err)
	}
	wakeSandboxRuns()
	return &paasv1.FireSandboxTriggerResponse{RunId: id}, nil
}

func (service SandboxService) DeleteSandboxTrigger(ctx context.Context, request *paasv1.DeleteSandboxTriggerRequest) (*paasv1.DeleteSandboxTriggerResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	sandboxes, err := db.DeleteSandboxTrigger(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity))
	if err != nil {
		return nil, sandboxError("delete a trigger", err)
	}
	service.destroyAll(ctx, identity.OrganizationID, sandboxes)
	return &paasv1.DeleteSandboxTriggerResponse{}, nil
}

// signedTime is what the clocks of two machines can be apart.
const signedTime = 5 * time.Minute

// standardSignature is the one of Standard Webhooks: of the id, the time and the body.
func standardSignature(secret, id, at string, body []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil || len(key) < 24 {
		return "", errors.New("the secret is not valid")
	}
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s.%s.", id, at)
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// signedDelivery checks who sent a delivery, and returns what makes it the same as another one. Standard Webhooks signs
// its id. GitHub does not: whoever copies a delivery could send it with another id, so there it is the content.
func signedDelivery(secret string, header http.Header, body []byte, now time.Time) (id string, ok bool) {
	if given := header.Get("webhook-signature"); given != "" {
		id, at := header.Get("webhook-id"), header.Get("webhook-timestamp")
		seconds, err := strconv.ParseInt(at, 10, 64)
		if err != nil || id == "" || len(id) > 200 || now.Sub(time.Unix(seconds, 0)).Abs() > signedTime {
			return "", false
		}
		want, err := standardSignature(secret, id, at, body)
		if err != nil {
			return "", false
		}
		for one := range strings.FieldsSeq(given) {
			ok = hmac.Equal([]byte(one), []byte(want)) || ok
		}
		return "webhook:" + id, ok
	}
	sum := sha256.Sum256(body)
	return "content:" + hex.EncodeToString(sum[:]), verifyGitHubSignature(secret, header.Get("X-Hub-Signature-256"), body)
}

var hookID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// SandboxTriggerHook is POST /hooks/sandbox/{triggerID}.
func SandboxTriggerHook(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	limiter := NewRateLimiter(600)
	return func(w http.ResponseWriter, r *http.Request) {
		answer := func(status int, what string, more map[string]string) {
			body := map[string]string{"status": what}
			for name, value := range more {
				body[name] = value
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(body)
		}
		refuse := func(status int, why string) { answer(status, "refused", map[string]string{"reason": why}) }
		if !limiter.allow(addressGroup(clientAddress(r.RemoteAddr, r.Header.Values("X-Forwarded-For"), trustedProxies())), 0) {
			w.Header().Set("Retry-After", "60")
			refuse(http.StatusTooManyRequests, "too many requests from this address")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, db.MaxRunInput))
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				refuse(http.StatusRequestEntityTooLarge, "a delivery has at most 256 KiB")
			} else {
				refuse(http.StatusBadRequest, "the body did not arrive complete")
			}
			return
		}
		// The same answer for a trigger that does not exist and for a bad signature: nobody can look for them.
		const stranger = "the signature is not valid"
		id := strings.ToLower(r.PathValue("triggerID"))
		if !hookID.MatchString(id) {
			refuse(http.StatusUnauthorized, stranger)
			return
		}
		trigger, secret, err := db.HookTrigger(r.Context(), systemPool, id)
		if isNotFound(err) {
			refuse(http.StatusUnauthorized, stranger)
			return
		}
		if err != nil {
			slog.Error("read a trigger", "error", err)
			refuse(http.StatusInternalServerError, "Norix could not read the trigger")
			return
		}
		delivery, ok := signedDelivery(secret, r.Header, body, time.Now())
		if !ok {
			refuse(http.StatusUnauthorized, stranger)
			return
		}
		event := r.Header.Get("X-GitHub-Event")
		if event == "ping" || len(trigger.Events) > 0 && !slices.Contains(trigger.Events, event) {
			answer(http.StatusAccepted, "ignored", map[string]string{"reason": "this trigger does not want this event"})
			return
		}
		env := map[string]string{}
		if event != "" && len(event) <= 100 {
			env["NORIX_EVENT"] = event
		}
		run, fresh, err := db.Deliver(r.Context(), appPool, trigger.OrganizationID, trigger.ID, db.Delivery{ID: delivery, Input: body, Env: env})
		var problem *db.SandboxProblem
		switch {
		case errors.Is(err, db.ErrTriggerPaused):
			refuse(http.StatusConflict, err.Error())
		case errors.Is(err, db.ErrTriggerFull):
			w.Header().Set("Retry-After", "60")
			refuse(http.StatusTooManyRequests, err.Error())
		case errors.As(err, &problem):
			refuse(http.StatusUnprocessableEntity, problem.Message)
		case err != nil:
			slog.Error("save a delivery", "error", err)
			refuse(http.StatusInternalServerError, "Norix could not save the delivery")
		case fresh:
			wakeSandboxRuns()
			answer(http.StatusAccepted, "accepted", map[string]string{"run_id": run})
		default:
			answer(http.StatusAccepted, "repeated", map[string]string{"run_id": run})
		}
	}
}

func isNotFound(err error) bool {
	var problem *db.SandboxProblem
	return errors.As(err, &problem) && problem.Reason == db.SandboxNotFound
}

// sendResults sends the messages that are due, a few at the same time.
func (w *runWorker) sendResults(ctx context.Context) {
	due, err := db.DueRunResults(ctx, w.system)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("results of the triggers", "error", err)
		}
		return
	}
	var all sync.WaitGroup
	places := make(chan struct{}, 5)
	for _, it := range due {
		all.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			problem := ""
			if err := sendResult(ctx, it, gitssrf.PolicyFromEnv(), time.Now()); err != nil {
				problem = err.Error()
			}
			if ctx.Err() != nil {
				return
			}
			if err := db.EndRunResult(ctx, w.service.pool, it, problem); err != nil {
				slog.Error("save the result of a trigger", "error", err)
			}
		})
	}
	all.Wait()
}

func sendResult(ctx context.Context, it db.RunResult, policy gitssrf.Policy, now time.Time) error {
	run := it.Run
	data := map[string]any{
		"trigger_id": it.TriggerID, "trigger": it.TriggerName, "run_id": run.ID, "delivery_id": run.DeliveryID, "state": run.State, "exit_code": run.ExitCode, "attempt": run.Attempt,
		"stdout": run.Stdout, "stderr": run.Stderr, "output_cut": run.Cut, "message": run.Message, "artifacts_bytes": run.ArtifactsBytes,
	}
	for name, at := range map[string]*time.Time{"started_at": run.StartedAt, "finished_at": run.FinishedAt} {
		if at != nil {
			data[name] = at.UTC().Format(time.RFC3339Nano)
		}
	}
	body, err := json.Marshal(map[string]any{"type": "sandbox.run.ended", "timestamp": now.UTC().Format(time.RFC3339), "data": data})
	if err != nil {
		return err
	}
	at := strconv.FormatInt(now.Unix(), 10)
	signature, err := standardSignature(it.Secret, run.ID, at, body)
	if err != nil {
		return errors.New("its secret was saved with another key of the panel: make a new one")
	}
	if err := policy.ValidateWebhookURL(it.URL); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, it.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("the address is not valid")
	}
	for name, value := range map[string]string{"Content-Type": "application/json", "User-Agent": "Norix", "webhook-id": run.ID, "webhook-timestamp": at, "webhook-signature": signature} {
		request.Header.Set(name, value)
	}
	client := policy.HTTPClient(10 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return errors.New("the address does not answer")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1024))
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("the address answered %d", response.StatusCode)
	}
	return nil
}
