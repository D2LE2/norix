package api

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// From the request to the answer of the first command, as a program that uses the API sees it (#400, #425). It
// writes a table in NORIX_SANDBOX_LATENCY, and fails when it is much slower than what was measured.
func TestLiveSandboxLatency(t *testing.T) {
	to := os.Getenv("NORIX_SANDBOX_LATENCY")
	if to == "" {
		t.Skip("NORIX_SANDBOX_LATENCY has the file for the results")
	}
	file, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fmt.Fprintln(file, "| Isolation | How it starts | Times | p50 | p95 |\n|---|---|---|---|---|")
	// In milliseconds, for the p95 of a shared server with 4 processors: about 4 times what it takes there.
	limits := map[string]int64{"cold": 4000, "template": 3000, "ready": 800, "10 at once": 15000}
	eachTier(t, func(s *liveSandbox) {
		project := os.Getenv("NORIX_SANDBOX_PROJECT")
		name := fmt.Sprint("l", time.Now().UnixNano())
		shape := object{"projectId": project, "isolation": tierIsolation[s.tier], "memoryMb": 128, "diskMb": 256}
		with := func(more object) object {
			body := object{}
			for _, from := range []object{shape, more} {
				for key, value := range from {
					body[key] = value
				}
			}
			return body
		}
		one := func(template string) time.Duration {
			started := time.Now()
			made, problem := s.call("CreateSandbox", with(object{"name": fmt.Sprint("late-", started.UnixNano()), "template": template}))
			if problem != "" {
				t.Error(problem)
				return 0
			}
			id := made["sandbox"].(object)["id"]
			if out, problem := s.call("ExecSandbox", object{"id": id, "command": []string{"echo", "hi"}}); problem != "" || !strings.Contains(out["output"].(string), "hi") {
				t.Errorf("first command: %v %s", out, problem)
			}
			took := time.Since(started)
			s.call("DestroySandbox", object{"id": id})
			return took
		}
		say := func(how string, all []time.Duration) {
			slices.Sort(all)
			p50, p95 := all[len(all)/2].Milliseconds(), all[(len(all)*95+99)/100-1].Milliseconds()
			fmt.Fprintf(file, "| %s | %s | %d | %d ms | %d ms |\n", s.tier, how, len(all), p50, p95)
			if p95 > limits[how] {
				t.Errorf("%s, %s: the p95 is %d ms, and the limit is %d", s.tier, how, p95, limits[how])
			}
		}
		measure := func(how, template string, before func()) {
			var all []time.Duration
			for range 15 {
				before()
				time.Sleep(1700 * time.Millisecond) // Each one asks three times, and a token can ask 120 in a minute.
				all = append(all, one(template))
			}
			say(how, all)
		}
		one("blank") // The image.
		if rounds, _ := strconv.Atoi(os.Getenv("NORIX_LAB_ROUNDS")); rounds > 0 {
			template := "blank"
			if os.Getenv("NORIX_LAB_COLD") == "" {
				template = name
				id := s.do("BuildSandboxTemplate", with(object{"name": name, "steps": []string{"true"}, "egressMode": "deny"}))["template"].(object)["id"]
				for s.do("GetSandboxTemplate", object{"id": id})["template"].(object)["state"] == "building" {
					time.Sleep(300 * time.Millisecond)
				}
			}
			for n := range rounds {
				fmt.Println("round", n, time.Now().UTC().Format(time.TimeOnly))
				body := with(object{"template": template})
				if cpu, _ := strconv.Atoi(os.Getenv("NORIX_LAB_CPU")); cpu > 0 {
					body["cpu"] = cpu
				}
				s.many(file, body)
				time.Sleep(20 * time.Second)
			}
			return
		}
		measure("cold", "blank", func() {})

		id := s.do("BuildSandboxTemplate", with(object{"name": name, "steps": []string{"true"}, "egressMode": "deny"}))["template"].(object)["id"]
		for range 200 {
			if s.do("GetSandboxTemplate", object{"id": id})["template"].(object)["state"] != "building" {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		measure("template", name, func() {})

		pool := func(size int) {
			s.do("SetSandboxPool", object{"pool": with(object{"template": name, "size": size})})
		}
		pool(1)
		measure("ready", name, func() {
			for range 200 {
				if all := s.list("ListSandboxPools", "pools"); len(all) == 1 && all[0]["ready"] == 1.0 {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Fatal("no sandbox is ready")
		})
		pool(0)

		time.Sleep(20 * time.Second)
		all := make([]time.Duration, 10)
		var wait sync.WaitGroup
		for i := range all {
			wait.Go(func() { all[i] = one(name) })
		}
		wait.Wait()
		say("10 at once", all)
		time.Sleep(20 * time.Second)
		s.many(file, with(object{"template": name}))
		s.do("DeleteSandboxTemplate", object{"projectId": project, "name": name})
	})
}

// many keeps 50 sandboxes on the node at the same time, made by 10 clients, and asks all of them (#445).
func (s *liveSandbox) many(file io.Writer, body object) {
	const count, clients = 50, 10
	ids := make([]string, count)
	atOnce := func(work func(i int)) time.Duration {
		started, next, wait := time.Now(), make(chan int, count), sync.WaitGroup{}
		for i := range count {
			next <- i
		}
		close(next)
		for range clients {
			wait.Go(func() {
				for i := range next {
					work(i)
				}
			})
		}
		wait.Wait()
		return time.Since(started)
	}
	made := atOnce(func(i int) {
		mine := object{"name": fmt.Sprint("many-", i, "-", time.Now().UnixNano())}
		for key, value := range body {
			mine[key] = value
		}
		answer, problem := s.call("CreateSandbox", mine)
		if problem != "" {
			s.Errorf("sandbox %d: %s", i, problem)
			return
		}
		ids[i] = answer["sandbox"].(object)["id"].(string)
	})
	asked := atOnce(func(i int) {
		if ids[i] == "" {
			return
		}
		one := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier, id: ids[i]}
		if out := one.exec(nil, "hostname"); out.code != 0 || out.stdout == "" {
			s.Errorf("sandbox %d: %+v", i, out)
		}
	})
	time.Sleep(20 * time.Second)
	memory := 0.0
	for _, id := range ids {
		if id != "" {
			break; now := s.do("GetSandboxMetrics", object{"id": id})["metrics"].(object)
			bytes, _ := strconv.ParseFloat(fmt.Sprint(now["memoryBytes"]), 64)
			memory += bytes / (1 << 20)
		}
	}
	fmt.Fprintf(file, "\n%s: %d sandboxes from a template at the same time, made in %.1f s by %d clients. One command in each: %.1f s. Memory of all: %.0f MiB, %.0f of each one.\n",
		s.tier, count, made.Seconds(), clients, asked.Seconds(), memory, memory/count)
	// About three times what each kind of machine of CI takes (#449). With 50 virtual machines inside of one of Amazon,
	// each of them waits much longer for a processor: 41 and 22 seconds, where one of Azure takes 12 and 1.
	most, mostAsked := 40*time.Second, 5*time.Second
	if vendor, _ := os.ReadFile("/sys/class/dmi/id/sys_vendor"); strings.HasPrefix(string(vendor), "Amazon") {
		most, mostAsked = 120*time.Second, 60*time.Second
	}
	if made > most || asked > mostAsked {
		s.Errorf("too slow: %s to make %d, and %s to ask them", made, count, asked)
	}
	atOnce(func(i int) { s.call("DestroySandbox", object{"id": ids[i]}) })
}
