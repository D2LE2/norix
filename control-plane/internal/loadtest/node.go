package main

import (
	"crypto/rand"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"
)

// heartbeat and watchSeconds are the ones of the agent.
const (
	heartbeat    = 10 * time.Second
	watchSeconds = 25
)

// node behaves as an agent whose containers start at once (agent/src/main.rs).
type node struct {
	id, token, boot string
	client          *http.Client
	mu              sync.Mutex
	sequence        int
	// The generation of each replica, and how many times it was started.
	replicas map[string]*replica
	seen     time.Time
	backoff  time.Duration
}

type replica struct {
	workload, container, image string
	generation                 float64
	port                       float64
	starts                     int
}

type desired struct {
	Fingerprint      string
	Changed          bool
	DesiredWorkloads []struct {
		ID, WorkloadID, Image, Action string
		KeepContainer                 bool
		DesiredGeneration             json64
		HostPort                      float64
	}
	DesiredNetwork *struct{ Generation json64 }
	DesiredEdge    *struct{ Generation json64 }
}

// json64 is a number that protobuf writes as text.
type json64 float64

func (n *json64) UnmarshalJSON(text []byte) error {
	_, err := fmt.Sscanf(string(text), `"%g"`, (*float64)(n))
	return err
}

func (l *lab) enroll(i int) (*node, error) {
	name := fmt.Sprintf("node-%02d", i)
	var join struct{ Token string }
	if err := l.rpc("AgentService/CreateJoinToken", object{"nodeName": name, "ttlSeconds": 3600}, &join); err != nil {
		return nil, err
	}
	n := &node{boot: rand.Text(), client: &http.Client{Timeout: time.Minute, Transport: address{newClient().Transport, fmt.Sprintf("10.20.0.%d", i+1)}}, replicas: map[string]*replica{}}
	var out struct{ NodeID, NodeToken string }
	if err := call(n.client, "", "/api/v1.AgentService/EnrollNode", object{"joinToken": join.Token, "nodeName": name, "capabilities": capabilities(name)}, &out); err != nil {
		return nil, err
	}
	n.id, n.token = out.NodeID, out.NodeToken
	return n, nil
}

// address gives each node its own one, as if it were another machine: the panel limits each address.
type address struct {
	http.RoundTripper
	ip string
}

func (a address) RoundTrip(request *http.Request) (*http.Response, error) {
	request.Header.Set("X-Forwarded-For", a.ip)
	return a.RoundTripper.RoundTrip(request)
}

func capabilities(name string) object {
	return object{"cpuCores": 4, "memoryTotalMb": 16000, "dockerSocket": true, "appUsage": true, "hostname": name, "agentVersion": "1.0.0"}
}

func (n *node) start(s *stats, stop <-chan struct{}, work *sync.WaitGroup, delay time.Duration) {
	work.Go(func() {
		n.repeat(stop, delay, func() time.Duration {
			if err := n.beat(s); err != nil {
				return n.wait()
			}
			n.backoff = 0
			return heartbeat
		})
	})
	work.Go(func() {
		known, backoff := "", time.Duration(0)
		n.repeat(stop, delay+time.Second, func() time.Duration {
			var out desired
			if err := call(n.client, n.token, "/api/v1.AgentService/WatchDesired", object{"nodeId": n.id, "knownFingerprint": known, "timeoutSeconds": watchSeconds}, &out); err != nil {
				s.add(false, "Agent: watch", 0, err)
				backoff = min(max(2*backoff, time.Second), 30*time.Second)
				return backoff
			}
			known, backoff = out.Fingerprint, 0
			if out.Changed {
				n.apply(s, out)
			}
			return 0
		})
	})
}

func (n *node) wait() time.Duration {
	n.backoff = min(max(2*n.backoff, time.Second), 30*time.Second)
	return n.backoff
}

func (n *node) repeat(stop <-chan struct{}, delay time.Duration, do func() time.Duration) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(delay):
			delay = do()
		}
	}
}

func (n *node) send(s *stats, name, method string, in, out any) error {
	begin := time.Now()
	err := call(n.client, n.token, "/api/v1.AgentService/"+method, in, out)
	s.add(false, "Agent: "+name, time.Since(begin), err)
	return err
}

func (n *node) beat(s *stats) error {
	n.mu.Lock()
	n.sequence++
	found, usage := []object{}, []object{}
	for id, item := range n.replicas {
		found = append(found, object{
			"workloadId": item.workload, "replicaId": id, "state": "running", "containerId": item.container, "image": item.image,
			"specHash": "0123456789abcdef0123456789abcdef", "generation": item.generation, "hostPort": item.port,
		})
		if n.sequence%3 == 0 { // The agent measures each 30 seconds.
			usage = append(usage, object{"replicaId": id, "cpuPercent": 1.5, "memoryBytes": 80 << 20, "memoryLimitBytes": 256 << 20})
		}
	}
	sequence := n.sequence
	n.mu.Unlock()
	var out desired
	if err := n.send(s, "heartbeat", "Heartbeat", object{
		"nodeId": n.id, "cpuUsagePercent": 20 + 10*math.Sin(float64(sequence)/6), "memoryFreeMb": 12000, "status": "online",
		"capabilities": capabilities("node"), "inventory": object{"bootId": n.boot, "sequence": sequence, "replicas": found}, "appUsage": usage,
	}, &out); err != nil {
		return err
	}
	n.mu.Lock()
	n.seen = time.Now()
	n.mu.Unlock()
	n.apply(s, out)
	return nil
}

func (n *node) apply(s *stats, want desired) {
	n.mu.Lock()
	reports := []object{}
	for _, item := range want.DesiredWorkloads {
		status, now := "running", n.replicas[item.ID]
		if item.Action == "stop" {
			status = "stopped"
			delete(n.replicas, item.ID)
			now = &replica{}
		} else if now == nil || item.Action == "run" && now.generation != float64(item.DesiredGeneration) {
			starts := 1
			if now != nil {
				starts += now.starts
			}
			now = &replica{workload: item.WorkloadID, container: rand.Text() + rand.Text(), image: item.Image, generation: float64(item.DesiredGeneration), port: item.HostPort, starts: starts}
			n.replicas[item.ID] = now
		}
		lines := make([]string, 40)
		for i := range lines {
			lines[i] = fmt.Sprintf(`203.0.113.%d - - "GET /products/%d HTTP/1.1" 200 1532 "-" "Mozilla/5.0"`, i, n.sequence+i)
		}
		reports = append(reports, object{
			"id": item.ID, "status": status, "containerId": now.container, "observedGeneration": float64(item.DesiredGeneration), "hostPort": item.HostPort,
			"ready": true, "probeStatusJson": `{"readiness":"pass","liveness":"none","message":""}`, "logLines": lines,
		})
	}
	n.mu.Unlock()
	if len(reports) > 0 {
		_ = n.send(s, "report of its apps", "ReportObserved", object{"nodeId": n.id, "workloads": reports}, nil)
	}
	if want.DesiredEdge != nil {
		_ = n.send(s, "report of the proxy", "ReportEdge", object{"nodeId": n.id, "edge": object{"generation": want.DesiredEdge.Generation, "status": "active"}}, nil)
	}
	if want.DesiredNetwork != nil {
		_ = n.send(s, "report of the network", "ReportNetwork", object{"nodeId": n.id, "network": object{"generation": want.DesiredNetwork.Generation, "status": "ready", "egressStatus": "active"}}, nil)
	}
}

// startsOf has how many times each node started each replica.
func startsOf(nodes []*node) map[string]int {
	out := map[string]int{}
	for _, n := range nodes {
		n.mu.Lock()
		for id, item := range n.replicas {
			out[id+" on "+n.id] = item.starts
		}
		n.mu.Unlock()
	}
	return out
}

// allBack says if every node has spoken with the panel since then.
func allBack(nodes []*node, since time.Time) bool {
	for _, n := range nodes {
		n.mu.Lock()
		back := n.seen.After(since)
		n.mu.Unlock()
		if !back {
			return false
		}
	}
	return true
}
