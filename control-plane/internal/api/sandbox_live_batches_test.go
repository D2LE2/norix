package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// A batch from the beginning to the end (#494): what each item gets, what comes back, and what is left.
func TestLiveSandboxBatches(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		sandbox := func(more object) object {
			body := object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "memoryMb": 128, "isolation": tierIsolation[s.tier]}
			for key, value := range more {
				body[key] = value
			}
			return body
		}
		whole := func(body object) (batch object, runs []any) {
			s.Helper()
			batch = s.do("CreateSandboxBatch", body)["batch"].(object)
			for end := time.Now().Add(4 * time.Minute); batch["finishedAt"] == nil; time.Sleep(300 * time.Millisecond) {
				if time.Now().After(end) {
					s.Fatalf("it does not end: %v", batch)
				}
				batch = s.do("GetSandboxBatch", object{"id": batch["id"]})["batch"].(object)
				if running, _ := batch["summary"].(object)["running"].(float64); running > batch["maxConcurrency"].(float64) {
					s.Errorf("%v at once", running)
				}
			}
			runs, _ = s.do("ListSandboxRuns", object{"id": "", "batchId": batch["id"], "limit": 100})["runs"].([]any)
			return batch, runs
		}
		text := func(run any, field string) string { value, _ := run.(object)[field].(string); return value }

		items := []object{}
		for i := range 8 {
			items = append(items, object{"input": base64.StdEncoding.EncodeToString(fmt.Append(nil, i))})
		}
		batch, runs := whole(object{
			"name": "squares", "maxConcurrency": 3, "items": items, "sandbox": sandbox(object{"secrets": object{"KEY": "the-secret-of-the-batch"}}),
			"command": []string{"sh", "-c", `read n || true; echo "$NORIX_ITEM $((n * n)) $KEY"`},
		})
		if got := batch["summary"].(object); got["total"] != 8.0 || got["succeeded"] != 8.0 || got["averageMs"] == nil {
			s.Errorf("the summary: %v", got)
		}
		for i, run := range runs {
			if want := fmt.Sprintf("%d %d ***\n", i+1, i*i); text(run, "stdout") != want || text(run, "sandboxId") != "" {
				s.Errorf("the item %d: %v", i+1, run)
			}
		}

		batch, runs = whole(object{
			"name": "mixed", "maxConcurrency": 4, "timeoutSeconds": 3, "attempts": 2, "artifacts": []string{"/root/out", "/root/nothing"}, "sandbox": sandbox(nil),
			"items": []object{
				{"name": "slow", "command": []string{"sleep", "60"}},
				{"name": "bad", "command": []string{"sh", "-c", "echo no >&2; exit 7"}},
				{"name": "second", "command": []string{"sh", "-c", `mkdir /root/out; echo "attempt $NORIX_ATTEMPT" >/root/out/report; [ "$NORIX_ATTEMPT" = 2 ]`}},
				{"name": "long", "command": []string{"sh", "-c", "yes | head -c 2000000; echo the end"}},
			},
		})
		if got := batch["summary"].(object); got["timeout"] != 1.0 || got["failed"] != 1.0 || got["succeeded"] != 2.0 {
			s.Errorf("the summary: %v", got)
		}
		if len(runs) != 4 {
			s.Fatalf("its items: %v", runs)
		}
		if text(runs[0], "state") != "timeout" || runs[0].(object)["attempt"] != 2.0 {
			s.Errorf("the slow one: %v", runs[0])
		}
		if text(runs[1], "state") != "failed" || runs[1].(object)["exitCode"] != 7.0 || text(runs[1], "stderr") != "no\n" {
			s.Errorf("the bad one: %v", runs[1])
		}
		if out := text(runs[3], "stdout"); len(out) != 64<<10 || !strings.HasSuffix(out, "the end\n") || runs[3].(object)["outputCut"] != true {
			s.Errorf("the long one: %d", len(out))
		}
		if text(runs[2], "state") != "succeeded" || runs[2].(object)["artifactsBytes"] == nil {
			s.Fatalf("the second attempt: %v", runs[2])
		}
		answer := s.request("GET", "/api/sandbox-runs/"+text(runs[2], "id")+"/artifacts", nil)
		defer answer.Body.Close()
		packed, err := gzip.NewReader(answer.Body)
		s.must(err)
		found := ""
		for files := tar.NewReader(packed); ; {
			one, err := files.Next()
			if err == io.EOF {
				break
			}
			s.must(err)
			if strings.HasSuffix(one.Name, "root/out/report") {
				data, _ := io.ReadAll(files)
				found = string(bytes.TrimSpace(data))
			}
		}
		if found != "attempt 2" {
			s.Errorf("its files: %q", found)
		}

		// Cancelled: nothing is left.
		batch = s.do("CreateSandboxBatch", object{"name": "long", "sandbox": sandbox(nil), "command": []string{"sleep", "600"}, "items": []object{{}, {}, {}}, "maxConcurrency": 2})["batch"].(object)
		for range 100 {
			if got := s.do("GetSandboxBatch", object{"id": batch["id"]})["batch"].(object)["summary"].(object); got["running"] == 2.0 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		time.Sleep(2 * time.Second)
		if got := s.do("CancelSandboxBatch", object{"id": batch["id"]})["batch"].(object); got["summary"].(object)["cancelled"] != 3.0 || got["finishedAt"] == nil {
			s.Errorf("cancelled: %v", got)
		}
		s.do("DeleteSandboxBatch", object{"id": batch["id"]})
		left := -1
		for range 50 {
			left = 0
			all, _ := s.do("ListSandboxes", object{})["sandboxes"].([]any)
			for _, it := range all {
				if one := it.(object); strings.HasPrefix(one["name"].(string), "run-") && one["state"] != "SANDBOX_STATE_DELETED" {
					left++
				}
			}
			if left == 0 {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if left != 0 {
			s.Errorf("%d sandboxes are left", left)
		}
		if _, problem := s.call("CreateSandboxBatch", object{"name": "x", "items": []object{{}}, "command": []string{"true"}, "sandbox": sandbox(object{"name": "mine"})}); !strings.Contains(problem, "no name") {
			s.Errorf("with a name: %q", problem)
		}
	})
}
