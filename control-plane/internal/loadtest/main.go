// Command loadtest measures a real panel and PostgreSQL with 100 apps, 32 simulated nodes, and people with the
// pages of the panel open (#679). The nodes send what an agent sends, at its intervals, and start no container.
//
//	go run ./internal/loadtest                       # ten minutes
//	go run ./internal/loadtest -duration 1h          # does the memory grow?
//	go run ./internal/loadtest -duration 1m -check   # CI: fails far from the objectives
//
// It needs Docker, for a disposable PostgreSQL, and removes only what it created. NORIX_CP_BIN: a panel that is
// already built.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sync"
	"time"
)

type options struct {
	Nodes, Apps, People int
	Duration            time.Duration
	check               bool
	json                string
	slow                float64
}

// The objectives of #679.
const (
	maxP95MS     = 200
	maxMemoryMiB = 500
	maxReconnect = time.Minute
	// More than this in the last third of a long run is a leak, and not noise.
	maxGrowth = 1.15
)

type report struct {
	Date        string            `json:"date"`
	Machine     string            `json:"machine"`
	Options     options           `json:"options"`
	Pages       map[string]timing `json:"pages"`
	Agents      map[string]timing `json:"agents"`
	Panel       usage             `json:"panel"`
	PostgreSQL  usage             `json:"postgresql"`
	Connections int               `json:"connections"`
	ReconnectS  float64           `json:"reconnect_seconds"`
	Moved       int               `json:"apps_restarted_before"`
	Restarted   int               `json:"apps_restarted"`
	Growth      float64           `json:"memory_growth"`
	Errors      map[string]int    `json:"errors"`
}

func main() {
	var o options
	flag.IntVar(&o.Nodes, "nodes", 32, "simulated nodes")
	flag.IntVar(&o.Apps, "apps", 100, "apps, all in one project")
	flag.IntVar(&o.People, "people", 8, "open tabs of the panel")
	flag.DurationVar(&o.Duration, "duration", 10*time.Minute, "how long to measure")
	flag.BoolVar(&o.check, "check", false, "fail when an objective is not met")
	flag.StringVar(&o.json, "json", "", "also write the result to this file")
	flag.Float64Var(&o.slow, "slow", 1, "with -check, accept times this many times longer: a shared machine is slower")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	lab, err := newLab()
	if err != nil {
		return err
	}
	defer lab.close()
	if err := lab.start(); err != nil {
		return err
	}
	if err := lab.signUp(); err != nil {
		return err
	}
	log("%d nodes and %d apps", o.Nodes, o.Apps)
	stats := newStats()
	stop := make(chan struct{})
	var work sync.WaitGroup
	defer func() {
		close(stop)
		lab.stopPanel() // It ends the long waits of the nodes.
		work.Wait()
	}()
	nodes := make([]*node, o.Nodes)
	for i := range nodes {
		if nodes[i], err = lab.enroll(i); err != nil {
			return err
		}
	}
	for i, n := range nodes {
		// Real agents do not start at the same moment.
		n.start(stats, stop, &work, time.Duration(i)*heartbeat/time.Duration(o.Nodes))
	}
	if err := lab.deploy(o.Apps); err != nil {
		return err
	}
	if err := lab.waitRunning(o.Apps, 3*time.Minute); err != nil {
		return err
	}

	for i := range o.People {
		person(lab, stats, stop, &work, i)
	}
	time.Sleep(5 * time.Second)
	// Creating an app and deploying it at once can start it twice: that is not a restart.
	settled := startsOf(nodes)
	stats.reset()
	_, _ = lab.sql("select pg_stat_statements_reset()")
	log("measuring for %s", o.Duration)
	result := report{Date: time.Now().UTC().Format("2006-01-02"), Machine: machine(), Options: o}
	result.Panel, result.PostgreSQL, result.Connections, result.Growth = lab.watch(o.Duration)
	result.Pages, result.Agents, result.Errors = stats.summary()
	if queries, err := lab.sql("select round(total_exec_time) || ' ms, ' || calls || ' calls, ' || left(regexp_replace(query, '\\s+', ' ', 'g'), 150) from pg_stat_statements order by total_exec_time desc limit 12"); err == nil {
		log("the queries that take the most time:\n%s", queries)
	}

	for name, count := range startsOf(nodes) {
		if count != settled[name] {
			result.Moved++
			log("started again without a restart of the panel: %s", name)
		}
	}
	settled = startsOf(nodes)

	log("restarting the panel with every node connected")
	before := lab.generations()
	stats.pause(true) // It does not answer while it restarts: that is not an error.
	begin := time.Now()
	if err := lab.restartPanel(); err != nil {
		return err
	}
	if err := waitFor("every node", 3*time.Minute, func() bool { return allBack(nodes, begin) }); err != nil {
		return err
	}
	result.ReconnectS = time.Since(begin).Seconds()
	time.Sleep(2 * heartbeat)
	for id, generation := range lab.generations() {
		if before[id] != generation {
			log("another version of the app %s", id)
			result.Restarted++
		}
	}
	for name, count := range startsOf(nodes) {
		if count != settled[name] {
			log("started again with the panel: %s", name)
			result.Restarted++
		}
	}

	fmt.Println(result.markdown())
	if o.json != "" {
		text, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(o.json, text, 0o644); err != nil {
			return err
		}
	}
	if o.check {
		return result.verdict()
	}
	return nil
}

func (r report) verdict() error {
	var problems []error
	bad := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	for name, page := range r.Pages {
		if limit := maxP95MS * r.Options.slow; page.P95 > limit {
			bad("p95 of %s is %.0f ms, more than %.0f", name, page.P95, limit)
		}
	}
	if total := r.Panel.MemoryMiB + r.PostgreSQL.MemoryMiB; total > maxMemoryMiB {
		bad("the panel and PostgreSQL use %.0f MiB, more than %d", total, maxMemoryMiB)
	}
	if limit := maxReconnect.Seconds() * r.Options.slow; r.ReconnectS > limit {
		bad("the nodes came back in %.0f s, more than %.0f", r.ReconnectS, limit)
	}
	if r.Restarted+r.Moved > 0 {
		bad("%d apps restarted with the panel, and %d before", r.Restarted, r.Moved)
	}
	if r.Options.Duration >= 30*time.Minute && r.Growth > maxGrowth {
		bad("the memory of the panel grew %.0f %%", (r.Growth-1)*100)
	}
	for what, count := range r.Errors {
		bad("%d errors: %s", count, what)
	}
	return errors.Join(problems...)
}

func log(format string, args ...any) { fmt.Fprintf(os.Stderr, "[load] "+format+"\n", args...) }
