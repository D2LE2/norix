package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

type timing struct {
	Count int     `json:"count"`
	P50   float64 `json:"p50_ms"`
	P95   float64 `json:"p95_ms"`
	P99   float64 `json:"p99_ms"`
}

type usage struct {
	MemoryMiB  float64 `json:"memory_mib"` // the most
	CPUPercent float64 `json:"cpu_percent"`
}

// stats has the times of the pages and of the calls of the agents.
type stats struct {
	mu     sync.Mutex
	pages  map[string][]float64
	agents map[string][]float64
	errors map[string]int
	paused bool
}

func newStats() *stats {
	s := &stats{}
	s.reset()
	return s
}

func (s *stats) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages, s.agents, s.errors = map[string][]float64{}, map[string][]float64{}, map[string]int{}
}

func (s *stats) pause(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = on
}

func (s *stats) add(page bool, name string, spent time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused {
		return
	}
	if err != nil {
		s.errors[name+": "+err.Error()]++
		return
	}
	into := s.agents
	if page {
		into = s.pages
	}
	into[name] = append(into[name], float64(spent.Microseconds())/1000)
}

func (s *stats) summary() (pages, agents map[string]timing, errors map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := func(all map[string][]float64) map[string]timing {
		out := map[string]timing{}
		for name, times := range all {
			slices.Sort(times)
			at := func(p int) float64 { return times[min(len(times)-1, len(times)*p/100)] }
			out[name] = timing{len(times), at(50), at(95), at(99)}
		}
		return out
	}
	return sum(s.pages), sum(s.agents), maps.Clone(s.errors)
}

func (r report) markdown() string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("%d nodes, %d apps and %d open tabs, for %s. %s, %s.\n", r.Options.Nodes, r.Options.Apps, r.Options.People, r.Options.Duration, r.Machine, r.Date)
	line("| Page | Times | p50 | p95 | p99 |\n|---|---:|---:|---:|---:|")
	for _, all := range []map[string]timing{r.Pages, r.Agents} {
		for _, name := range slices.Sorted(maps.Keys(all)) {
			t := all[name]
			line("| %s | %d | %.1f ms | %.1f ms | %.1f ms |", name, t.Count, t.P50, t.P95, t.P99)
		}
	}
	line("\n| Measure | Result |\n|---|---:|")
	line("| Panel, memory at most | %.1f MiB |\n| Panel, processor | %.1f %% of a core |", r.Panel.MemoryMiB, r.Panel.CPUPercent)
	line("| PostgreSQL, memory at most | %.1f MiB |\n| PostgreSQL, processor | %.1f %% of a core |", r.PostgreSQL.MemoryMiB, r.PostgreSQL.CPUPercent)
	line("| Connections to PostgreSQL, at most | %d |", r.Connections)
	line("| Memory of the panel, last third against the first | %+.1f %% |", (r.Growth-1)*100)
	line("| Every node back after a restart of the panel | %.1f s |", r.ReconnectS)
	line("| Apps that started again during the test | %d |", r.Moved)
	line("| Apps that restarted with the panel | %d |", r.Restarted)
	total := 0
	for _, what := range slices.Sorted(maps.Keys(r.Errors)) {
		total += r.Errors[what]
	}
	line("| Errors | %d |", total)
	for _, what := range slices.Sorted(maps.Keys(r.Errors)) {
		line("\n- %d × %s", r.Errors[what], what)
	}
	return b.String()
}
