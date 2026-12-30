package api

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// JobService has the scheduled jobs (#482).
type JobService struct{ pool *pgxpool.Pool }

func NewJobService(pool *pgxpool.Pool) JobService { return JobService{pool: pool} }

func jobSession(ctx context.Context) (auth.SessionIdentity, error) {
	identity, ok := SessionFromContext(ctx)
	return identity, requireSession(identity, ok)
}

func jobChange(ctx context.Context) (auth.SessionIdentity, db.AuditActor, error) {
	identity, err := jobSession(ctx)
	if err == nil {
		err = requireMutator(identity)
	}
	return identity, db.AuditActor{UserID: identity.UserID, Email: identity.Email}, err
}

func jobIDs(job db.Job) error {
	for _, id := range []string{job.EnvironmentID, job.WorkloadID} {
		if id != "" && !isUUID(id) {
			return invalidArgument("the environment or the app is not valid")
		}
	}
	return nil
}

func jobFailure(what string, err error) error {
	switch {
	case errors.Is(err, db.ErrJobNotFound):
		return connect.NewError(connect.CodeNotFound, "job not found")
	case errors.Is(err, db.ErrJob), errors.Is(err, db.ErrEnvironmentInvalid):
		return failedPrecondition(err.Error())
	}
	return internalError(what, err)
}

func (service JobService) CreateJob(ctx context.Context, request *paasv1.CreateJobRequest) (*paasv1.CreateJobResponse, error) {
	identity, actor, err := jobChange(ctx)
	if err != nil {
		return nil, err
	}
	job := jobFromProto(request.GetJob())
	job.ID, job.Paused = "", false
	if !isUUID(job.ProjectID) {
		return nil, invalidArgument("project_id is required")
	}
	if err := jobIDs(job); err != nil {
		return nil, err
	}
	err = db.CheckProjectQuota(ctx, service.pool, identity.OrganizationID, job.ProjectID, db.QuotaDelta{AdditionalWorkloads: 1})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, "project not found")
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeResourceExhausted, err.Error())
	}
	saved, err := db.SaveJob(ctx, service.pool, identity.OrganizationID, job, request.GetVariables(), actor)
	if err != nil {
		return nil, jobFailure("create job", err)
	}
	return &paasv1.CreateJobResponse{Job: jobToProto(saved)}, nil
}

func (service JobService) UpdateJob(ctx context.Context, request *paasv1.UpdateJobRequest) (*paasv1.UpdateJobResponse, error) {
	identity, actor, err := jobChange(ctx)
	if err != nil {
		return nil, err
	}
	job := jobFromProto(request.GetJob())
	if job.ID == "" {
		return nil, invalidArgument("id is required")
	}
	if err := jobIDs(job); err != nil {
		return nil, err
	}
	saved, err := db.SaveJob(ctx, service.pool, identity.OrganizationID, job, request.GetVariables(), actor)
	if err != nil {
		return nil, jobFailure("update job", err)
	}
	return &paasv1.UpdateJobResponse{Job: jobToProto(saved)}, nil
}

func (service JobService) GetJob(ctx context.Context, request *paasv1.GetJobRequest) (*paasv1.GetJobResponse, error) {
	identity, err := jobSession(ctx)
	if err != nil {
		return nil, err
	}
	job, err := db.GetJob(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, jobFailure("get job", err)
	}
	return &paasv1.GetJobResponse{Job: jobToProto(job)}, nil
}

func (service JobService) ListJobs(ctx context.Context, request *paasv1.ListJobsRequest) (*paasv1.ListJobsResponse, error) {
	identity, err := jobSession(ctx)
	if err != nil {
		return nil, err
	}
	jobs, err := db.ListJobs(ctx, service.pool, identity.OrganizationID, request.GetProjectId())
	if err != nil {
		return nil, jobFailure("list jobs", err)
	}
	out := &paasv1.ListJobsResponse{}
	for _, job := range jobs {
		out.Jobs = append(out.Jobs, jobToProto(job))
	}
	return out, nil
}

func (service JobService) DeleteJob(ctx context.Context, request *paasv1.DeleteJobRequest) (*paasv1.DeleteJobResponse, error) {
	identity, actor, err := jobChange(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.DeleteJob(ctx, service.pool, identity.OrganizationID, request.GetId(), actor); err != nil {
		return nil, jobFailure("delete job", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.DeleteJobResponse{}, nil
}

func (service JobService) RunJob(ctx context.Context, request *paasv1.RunJobRequest) (*paasv1.RunJobResponse, error) {
	identity, actor, err := jobChange(ctx)
	if err != nil {
		return nil, err
	}
	run, err := db.RunJob(ctx, service.pool, identity.OrganizationID, request.GetId(), actor)
	if err != nil {
		return nil, jobFailure("run job", err)
	}
	NotifyDesiredChanged("")
	return &paasv1.RunJobResponse{Run: jobRunToProto(run)}, nil
}

func (service JobService) ListJobRuns(ctx context.Context, request *paasv1.ListJobRunsRequest) (*paasv1.ListJobRunsResponse, error) {
	identity, err := jobSession(ctx)
	if err != nil {
		return nil, err
	}
	runs, err := db.ListJobRuns(ctx, service.pool, identity.OrganizationID, request.GetJobId())
	if err != nil {
		return nil, jobFailure("list job runs", err)
	}
	out := &paasv1.ListJobRunsResponse{}
	for _, run := range runs {
		out.Runs = append(out.Runs, jobRunToProto(run))
	}
	return out, nil
}

func (service JobService) GetJobRun(ctx context.Context, request *paasv1.GetJobRunRequest) (*paasv1.GetJobRunResponse, error) {
	identity, err := jobSession(ctx)
	if err != nil {
		return nil, err
	}
	run, err := db.GetJobRun(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, jobFailure("get job run", err)
	}
	return &paasv1.GetJobRunResponse{Run: jobRunToProto(run), Log: run.Log}, nil
}

func (service JobService) GetJobTimes(ctx context.Context, request *paasv1.GetJobTimesRequest) (*paasv1.GetJobTimesResponse, error) {
	if _, err := jobSession(ctx); err != nil {
		return nil, err
	}
	times, err := db.JobTimes(request.GetSchedule(), request.GetTimeZone(), time.Now(), 3)
	if err != nil {
		return nil, invalidArgument(err.Error())
	}
	out := &paasv1.GetJobTimesResponse{}
	for _, at := range times {
		out.Times = append(out.Times, optionalTime(&at))
	}
	return out, nil
}

func jobFromProto(job *paasv1.Job) db.Job {
	return db.Job{
		ID: job.GetId(), ProjectID: job.GetProjectId(), EnvironmentID: job.GetEnvironmentId(), Name: job.GetName(),
		WorkloadID: job.GetWorkloadId(), Image: job.GetImage(), Command: job.GetCommand(), Schedule: job.GetSchedule(), TimeZone: job.GetTimeZone(),
		ConcurrencyPolicy: job.GetConcurrencyPolicy(), MaxRetries: job.GetMaxRetries(), TimeoutSeconds: job.GetTimeoutSeconds(), Paused: job.GetPaused(),
	}
}

func jobToProto(job db.Job) *paasv1.Job {
	out := &paasv1.Job{
		Id: job.ID, ProjectId: job.ProjectID, EnvironmentId: job.EnvironmentID, Name: job.Name,
		WorkloadId: job.WorkloadID, WorkloadName: job.WorkloadName, Image: job.Image, Command: job.Command, Schedule: job.Schedule, TimeZone: job.TimeZone,
		ConcurrencyPolicy: job.ConcurrencyPolicy, MaxRetries: job.MaxRetries, TimeoutSeconds: job.TimeoutSeconds, Paused: job.Paused,
		VariableNames: job.Variables, NextAt: optionalTime(job.NextAt), CreatedAt: optionalTime(&job.CreatedAt),
	}
	if job.LastRun != nil {
		out.LastRun = jobRunToProto(*job.LastRun)
	}
	return out
}

func jobRunToProto(run db.JobRun) *paasv1.JobRun {
	return &paasv1.JobRun{
		Id: run.ID, JobId: run.JobID, Manual: run.ScheduledAt == nil, Status: run.Status, Reason: run.Reason, Error: run.Error,
		ExitCode: run.ExitCode, Attempt: run.Attempt, NodeName: run.NodeName, ScheduledAt: optionalTime(run.ScheduledAt),
		CreatedAt: optionalTime(&run.CreatedAt), StartedAt: optionalTime(run.StartedAt), FinishedAt: optionalTime(run.FinishedAt),
	}
}
