package norix

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTheReasonOfAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"failed_precondition","message":"no gVisor","details":[{"type":"v1.SandboxError","value":"CAU"}]}`))
	}))
	defer server.Close()
	_, err := New(server.URL, "t").NewSandbox(t.Context(), SandboxOptions{ProjectID: "p"})
	var refused *Error
	if !errors.As(err, &refused) || *refused != (Error{"no gVisor", "failed_precondition", "ISOLATION"}) {
		t.Errorf("%#v", err)
	}
}

// With a panel and a node: test/smoke/sandboxes.sh
func TestLive(t *testing.T) {
	project := os.Getenv("NORIX_SANDBOX_PROJECT")
	if project == "" {
		t.Skip("NORIX_SANDBOX_PROJECT, NORIX_API and NORIX_TOKEN are missing")
	}
	ctx, client := t.Context(), New(os.Getenv("NORIX_API"), os.Getenv("NORIX_TOKEN"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	box, err := client.NewSandbox(ctx, SandboxOptions{ProjectID: project, Env: map[string]string{"COLOR": "blue"}, MemoryMB: 128})
	must(err)
	defer func() { must(box.Destroy(ctx)) }()
	if box.State != "running" {
		t.Errorf("%+v", box)
	}
	result, err := box.Run(ctx, RunOptions{Stdin: []byte("typed"), Cwd: "/tmp"}, "sh", "-c", "echo $COLOR $(pwd) $(cat); echo bad >&2; exit 5")
	must(err)
	if string(result.Stdout) != "blue /tmp typed\n" || string(result.Stderr) != "bad\n" || result.ExitCode != 5 {
		t.Errorf("%+v", result)
	}
	if result, err = box.Run(ctx, RunOptions{Timeout: time.Second}, "sleep", "9"); err != nil || !result.TimedOut || result.ExitCode != 124 {
		t.Errorf("a limit of time: %+v %v", result, err)
	}
	big := bytes.Repeat([]byte("0123456789"), 300_000)
	must(box.WriteFile(ctx, "/root/a b/big", bytes.NewReader(big)))
	file, err := box.ReadFile(ctx, "/root/a b/big")
	must(err)
	back, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(back, big) {
		t.Errorf("the file came back with %d bytes: %v", len(back), err)
	}
	var refused *Error
	if _, err := box.ReadFile(ctx, "/no"); !errors.As(err, &refused) || refused.Reason != "FILE" {
		t.Errorf("a file that is not there: %v", err)
	}
	copy, err := box.Snapshot(ctx, box.Name, false)
	must(err)
	other, err := client.NewSandbox(ctx, SandboxOptions{ProjectID: project, SnapshotID: copy})
	must(err)
	result, err = other.Run(ctx, RunOptions{}, "sh", "-c", "wc -c < '/root/a b/big'")
	if must(err); strings.TrimSpace(string(result.Stdout)) != "3000000" {
		t.Errorf("from a copy: %s", result.Stdout)
	}
	must(other.Destroy(ctx))
	must(client.SandboxAPI(ctx, "DeleteSandboxSnapshot", map[string]any{"id": copy}, nil))
	twins, err := box.Fork(ctx, 2, true)
	must(err)
	for _, twin := range twins {
		must(twin.Destroy(ctx))
	}
	if len(twins) != 2 || twins[0].ID == twins[1].ID {
		t.Errorf("forks: %+v", twins)
	}
	point, err := box.Checkpoint(ctx, "break it", 1)
	must(err)
	_, err = box.Run(ctx, RunOptions{}, "rm", "-rf", "/root/a b")
	must(err)
	must(box.Restore(ctx, point.ID))
	if all, err := box.Checkpoints(ctx); err != nil || len(all) != 1 || !all[0].Current || all[0].Label != "break it" {
		t.Errorf("checkpoints: %+v %v", all, err)
	}
	if back, err := box.Run(ctx, RunOptions{}, "test", "-f", "/root/a b/big"); err != nil || back.ExitCode != 0 {
		t.Errorf("after going back: %+v %v", back, err)
	}
	batch, err := client.NewBatch(ctx, BatchOptions{Sandbox: SandboxOptions{ProjectID: project}, Command: []string{"sh", "-c", "cat; exit $NORIX_ITEM"}, Items: []BatchItem{{Input: []byte("a"), Name: "0"}, {Input: []byte("b"), Name: "4"}}})
	must(err)
	codes := []any{}
	for run, err := range batch.Results(ctx) {
		must(err)
		codes = append(codes, run.Stdout, run.ExitCode, run.State)
	}
	if got := fmt.Sprint(codes); got != "[a 0 succeeded b 4 failed]" {
		t.Errorf("a batch: %s", got)
	}
	must(batch.Delete(ctx))
	if box.Tier == "microvm" {
		must(box.Pause(ctx))
		must(box.Resume(ctx))
	} else {
		must(box.Stop(ctx))
		must(box.Start(ctx))
	}
	if box.State != "running" {
		t.Errorf("%+v", box)
	}
}
