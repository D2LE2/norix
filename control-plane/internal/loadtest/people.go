package main

import (
	"math/rand/v2"
	"sync"
	"time"
)

type request struct {
	path string
	body any
}

// pages has what each page of the web panel asks for, all at once, and how often it asks again.
func (l *lab) pages() []struct {
	name  string
	every time.Duration
	calls func() []request
} {
	list := func(service string) request { return request{"/api/v1." + service, object{}} }
	apps := request{"/api/v1.WorkloadService/ListWorkloads", object{"projectId": l.project}}
	app := func() string { return l.apps[rand.IntN(len(l.apps))] }
	return []struct {
		name  string
		every time.Duration
		calls func() []request
	}{
		{"Home", 5 * time.Second, func() []request { return []request{{path: "/api/home"}} }},
		{"Projects", 5 * time.Second, func() []request { return []request{list("ProjectService/ListProjects")} }},
		{"A project", 4 * time.Second, func() []request { return []request{{path: "/api/projects/" + l.project}} }},
		{"An app", 4 * time.Second, func() []request {
			return []request{apps, list("AgentService/ListNodes"), {path: "/api/apps/" + app() + "/deployments"}, {path: "/api/apps/" + app() + "/usage"}}
		}},
		{"The log of an app", 4 * time.Second, func() []request {
			return []request{apps, list("AgentService/ListNodes"), {"/api/v1.WorkloadService/GetWorkloadLogs", object{"workloadId": app()}}}
		}},
		{"Nodes", 4 * time.Second, func() []request { return []request{list("AgentService/ListNodes")} }},
		{"Metrics", 15 * time.Second, func() []request { return []request{{path: "/api/metrics"}} }},
	}
}

// menu is what every page asks for, besides its own things (DashboardShell and TaskIndicator).
var menu = []struct {
	every time.Duration
	calls []request
}{
	{5 * time.Second, []request{{path: "/api/tasks"}}},
	{15 * time.Second, []request{{"/api/v1.AgentService/ListNodes", object{}}, {"/api/v1.ProjectService/ListProjects", object{}}, {path: "/api/domains"}, {path: "/api/status"}}},
}

// person has one page open, and goes to another one each half minute.
func person(l *lab, s *stats, stop <-chan struct{}, work *sync.WaitGroup, i int) {
	client := newClient()
	look := func(name string, calls []request) {
		begin := time.Now()
		failures := make([]error, len(calls))
		var all sync.WaitGroup
		for i, item := range calls {
			all.Go(func() { failures[i] = call(client, l.token, item.path, item.body, nil) })
		}
		all.Wait()
		for i, err := range failures {
			if err != nil {
				s.add(true, name+" "+calls[i].path, 0, err)
				return
			}
		}
		s.add(true, name, time.Since(begin), nil)
	}
	every := func(period time.Duration, do func()) {
		work.Go(func() {
			timer := time.NewTimer(time.Duration(rand.Int64N(int64(period))))
			defer timer.Stop()
			for {
				select {
				case <-stop:
					return
				case <-timer.C:
					do()
					timer.Reset(period)
				}
			}
		})
	}
	for _, item := range menu {
		name := "The menu"
		if len(item.calls) == 1 {
			name = "The tasks"
		}
		every(item.every, func() { look(name, item.calls) })
	}
	pages := l.pages()
	work.Go(func() {
		for turn := i; ; turn++ {
			page := pages[turn%len(pages)]
			for end := time.Now().Add(30 * time.Second); time.Now().Before(end); {
				look(page.name, page.calls())
				select {
				case <-stop:
					return
				case <-time.After(page.every):
				}
			}
		}
	})
}
