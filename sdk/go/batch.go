package norix

import (
	"context"
	"io"
	"iter"
	"net/http"
	"time"
)

// The same work many times, each one in its own sandbox. docs/user/sandbox-batches.md

type BatchItem struct {
	Name    string            `json:"name,omitempty"`
	Command []string          `json:"command,omitempty"`
	Input   []byte            `json:"input,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type BatchOptions struct {
	Name string `json:"name"`
	// Sandbox is how each one is. They have no name, time, session or volumes of their own.
	Sandbox SandboxOptions `json:"sandbox"`
	// Command is for the items that do not have their own.
	Command        []string    `json:"command,omitempty"`
	Items          []BatchItem `json:"items"`
	MaxConcurrency int         `json:"maxConcurrency,omitempty"`
	TimeoutSeconds int         `json:"timeoutSeconds,omitempty"`
	Attempts       int         `json:"attempts,omitempty"`
	// Artifacts are files and folders to keep in the S3 of Backups, such as /root/report.
	Artifacts []string `json:"artifacts,omitempty"`
}

// Batch is how it goes. FinishedAt is empty until it ends.
type Batch struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FinishedAt string `json:"finishedAt"`
	Summary    struct {
		Total, Waiting, Running, Succeeded, Failed, Timeout, Cancelled int
		WaitingFor                                                     string
	} `json:"summary"`

	client *Client
}

// BatchRun is an item. State is waiting, running, succeeded, failed, timeout or cancelled.
type BatchRun struct {
	ID             string
	Position       int
	Name, State    string
	Attempt        int
	ExitCode       int
	Stdout, Stderr string
	Message        string
}

// NewBatch starts it, and returns at once.
func (c *Client) NewBatch(ctx context.Context, options BatchOptions) (*Batch, error) {
	if options.Name == "" {
		options.Name = "batch"
	}
	return c.batch(ctx, "CreateSandboxBatch", options)
}

func (c *Client) GetBatch(ctx context.Context, id string) (*Batch, error) {
	return c.batch(ctx, "GetSandboxBatch", map[string]any{"id": id})
}

func (c *Client) batch(ctx context.Context, method string, in any) (*Batch, error) {
	var out struct{ Batch Batch }
	if err := c.SandboxAPI(ctx, method, in, &out); err != nil {
		return nil, err
	}
	out.Batch.client = c
	return &out.Batch, nil
}

// Results gives each item when it ends, in the order of the items.
func (b *Batch) Results(ctx context.Context) iter.Seq2[BatchRun, error] {
	return func(yield func(BatchRun, error) bool) {
		for after := 0; ; {
			var out struct{ Runs []BatchRun }
			if err := b.client.SandboxAPI(ctx, "ListSandboxRuns", map[string]any{"batchId": b.ID, "after": after, "limit": 100}, &out); err != nil {
				yield(BatchRun{}, err)
				return
			}
			waits := false
			for _, run := range out.Runs {
				if waits = run.State == "waiting" || run.State == "running"; waits {
					break
				}
				after = run.Position
				if !yield(run, nil) {
					return
				}
			}
			if !waits && len(out.Runs) < 100 {
				return
			}
			if waits {
				select {
				case <-ctx.Done():
					yield(BatchRun{}, ctx.Err())
					return
				case <-time.After(time.Second):
				}
			}
		}
	}
}

// Artifacts are the files of an item, a .tar.gz. The caller closes it.
func (b *Batch) Artifacts(ctx context.Context, run BatchRun) (io.ReadCloser, error) {
	return b.client.send(ctx, http.MethodGet, "/api/sandbox-runs/"+run.ID+"/artifacts", "", nil)
}

// Cancel stops what runs. What ended stays.
func (b *Batch) Cancel(ctx context.Context) error {
	return b.client.SandboxAPI(ctx, "CancelSandboxBatch", map[string]any{"id": b.ID}, nil)
}

// Delete forgets its results and its files.
func (b *Batch) Delete(ctx context.Context) error {
	return b.client.SandboxAPI(ctx, "DeleteSandboxBatch", map[string]any{"id": b.ID}, nil)
}
