package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #482: who can do what with a job, and that the values of its variables never come back.
func TestJobsAPI(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("shop")
	settings := `"name":"night","image":"alpine","command":"date","schedule":"0 3 * * *","timeZone":"Europe/Madrid"`
	create := `{"job":{"projectId":"` + project + `",` + settings + `},"variables":{"TOKEN":"very-secret"}}`

	for name, token := range map[string]string{"a member": member, "another organization": stranger} {
		if status, body := f.call(token, "JobService/CreateJob", create); status == http.StatusOK {
			t.Errorf("%s created a job: %s", name, body)
		}
	}
	status, body := f.call(owner, "JobService/CreateJob", create)
	var created struct {
		Job struct {
			ID, NextAt    string
			VariableNames []string
		}
	}
	f.must(json.Unmarshal([]byte(body), &created))
	id := created.Job.ID
	if status != http.StatusOK || id == "" || created.Job.NextAt == "" || len(created.Job.VariableNames) != 1 || strings.Contains(body, "very-secret") {
		t.Fatalf("create = %d %s", status, body)
	}
	var stored string
	f.must(f.system.QueryRow(f.ctx, `SELECT env_vars::text FROM scheduled_jobs WHERE id = $1::uuid`, id).Scan(&stored))
	if strings.Contains(stored, "very-secret") {
		t.Fatal("the variables are not encrypted")
	}

	one, ofJob := `{"id":"`+id+`"}`, `{"jobId":"`+id+`"}`
	for _, call := range []struct{ procedure, body string }{{"JobService/GetJob", one}, {"JobService/ListJobRuns", ofJob}, {"JobService/ListJobs", `{}`}} {
		if status, body := f.call(member, call.procedure, call.body); status != http.StatusOK || strings.Contains(body, "very-secret") {
			t.Errorf("%s of a member = %d %s", call.procedure, status, body)
		}
	}
	if _, body := f.call(stranger, "JobService/ListJobs", `{}`); strings.Contains(body, id) {
		t.Errorf("another organization sees the job: %s", body)
	}
	for _, call := range []struct{ procedure, body string }{
		{"JobService/UpdateJob", `{"job":{"id":"` + id + `",` + settings + `}}`}, {"JobService/RunJob", one}, {"JobService/DeleteJob", one},
	} {
		if status, _ := f.call(member, call.procedure, call.body); status != http.StatusForbidden {
			t.Errorf("%s of a member = %d", call.procedure, status)
		}
		// The same answer as for a job that does not exist.
		mine, _ := f.call(stranger, call.procedure, strings.ReplaceAll(call.body, id, "00000000-0000-0000-0000-000000000001"))
		if other, _ := f.call(stranger, call.procedure, call.body); other != http.StatusNotFound || mine != other {
			t.Errorf("%s of another organization = %d, and of nothing = %d", call.procedure, other, mine)
		}
	}
	for _, call := range []struct{ procedure, body string }{{"JobService/GetJob", one}, {"JobService/ListJobRuns", ofJob}, {"JobService/GetJobRun", one}} {
		if status, _ := f.call(stranger, call.procedure, call.body); status != http.StatusNotFound {
			t.Errorf("%s of another organization = %d", call.procedure, status)
		}
	}

	if status, body := f.call(member, "JobService/GetJobTimes", `{"schedule":"0 3 * * *","timeZone":"Europe/Madrid"}`); status != http.StatusOK || strings.Count(body, "Z\"") != 3 {
		t.Errorf("times = %d %s", status, body)
	}
	if status, body := f.call(member, "JobService/GetJobTimes", `{"schedule":"no","timeZone":"UTC"}`); status != http.StatusBadRequest {
		t.Errorf("times of nothing = %d %s", status, body)
	}
	if status, body := f.call(owner, "JobService/DeleteJob", one); status != http.StatusOK {
		t.Errorf("delete = %d %s", status, body)
	}
}
