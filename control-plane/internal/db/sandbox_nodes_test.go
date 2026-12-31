package db

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestSandboxStates(t *testing.T) {
	states := []string{SandboxCreating, SandboxRunning, SandboxStopping, SandboxStopped, SandboxFailed, SandboxExpired, SandboxDeleted}
	for _, state := range states {
		if len(sandboxMoves[state]) == 0 && state != SandboxDeleted {
			t.Errorf("%s has no way out", state)
		}
		if state != SandboxDeleted && !SandboxCanMove(state, SandboxDeleted) {
			t.Errorf("%s cannot be destroyed", state)
		}
	}
	// Any orders and reports, in any order: what ended never comes back, and the node only runs what was asked.
	random := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		state, ended := SandboxCreating, false
		for range 30 {
			to := states[random.IntN(len(states))]
			if !SandboxCanMove(state, to) {
				continue
			}
			state = to
			if ended && (state != SandboxDeleted || SandboxWanted(state) != "") {
				t.Fatalf("a sandbox that ended is %s", state)
			}
			ended = ended || state == SandboxExpired || state == SandboxDeleted
			if run := SandboxWanted(state) == "run"; run != (state == SandboxCreating || state == SandboxRunning) {
				t.Fatalf("%s runs: %v", state, run)
			}
		}
	}
}

func TestChooseSandboxNode(t *testing.T) {
	weak := SandboxNode{ID: "weak", Tiers: []string{"container"}, Network: true, Usable: true, FreeCPU: 8, FreeMB: 8000}
	strong := SandboxNode{ID: "strong", Tiers: []string{"container", "gvisor"}, Network: true, Usable: true, FreeCPU: 8, Used: 9, FreeMB: 4000}
	other := SandboxNode{ID: "other", Tiers: []string{"container", "gvisor"}, Usable: true, FreeCPU: 8, Used: 2, FreeMB: 1000}
	virtual := SandboxNode{ID: "virtual", Tiers: []string{"container", "gvisor", "microvm"}, Network: true, Usable: true, FreeCPU: 8, Used: 20, FreeMB: 4000}
	paused := strong
	paused.ID, paused.Usable = "paused", false
	old := SandboxNode{ID: "old", Usable: true, FreeCPU: 8, FreeMB: 8000}
	for _, test := range []struct {
		name, isolation string
		change          func(*Sandbox)
		hosted          bool
		nodes           []SandboxNode
		node, tier      string
		reason          SandboxReason
	}{
		{name: "the best one", isolation: "best-available", nodes: []SandboxNode{weak, strong}, node: "strong", tier: "gvisor"},
		{name: "what there is", isolation: "best-available", nodes: []SandboxNode{weak}, node: "weak", tier: "container"},
		{name: "not on a panel for others", isolation: "best-available", hosted: true, nodes: []SandboxNode{weak}, reason: SandboxIsolation},
		{name: "asked on a panel for others", isolation: "allow-container", hosted: true, nodes: []SandboxNode{weak}, node: "weak", tier: "container"},
		{name: "never lower", isolation: "require-gvisor", nodes: []SandboxNode{weak}, reason: SandboxIsolation},
		{name: "never lower when it is paused", isolation: "require-gvisor", nodes: []SandboxNode{weak, paused}, reason: SandboxIsolation},
		{name: "a micro-VM", isolation: "require-microvm", nodes: []SandboxNode{strong, virtual}, node: "virtual", tier: "microvm"},
		{name: "a micro-VM without a node for it", isolation: "require-microvm", nodes: []SandboxNode{strong}, reason: SandboxIsolation},
		{name: "a micro-VM is the best one", isolation: "best-available", nodes: []SandboxNode{weak, strong, virtual}, node: "virtual", tier: "microvm"},
		{name: "also on a panel for others", isolation: "best-available", hosted: true, nodes: []SandboxNode{strong, virtual}, node: "virtual", tier: "microvm"},
		{name: "gVisor is gVisor", isolation: "require-gvisor", nodes: []SandboxNode{virtual}, node: "virtual", tier: "gvisor"},
		{name: "allowed is not preferred", isolation: "allow-container", nodes: []SandboxNode{weak, strong}, node: "strong", tier: "gvisor"},
		{name: "the one with fewer", isolation: "require-gvisor", nodes: []SandboxNode{strong, other}, node: "other", tier: "gvisor"},
		{name: "the one with the network", isolation: "require-gvisor", change: func(s *Sandbox) { s.EgressAllow = []string{"example.com"} }, nodes: []SandboxNode{strong, other}, node: "strong", tier: "gvisor"},
		{name: "no network", isolation: "require-gvisor", change: func(s *Sandbox) { s.EgressMode = "open" }, nodes: []SandboxNode{other}, reason: SandboxNoNode},
		{name: "the one with memory", isolation: "require-gvisor", change: func(s *Sandbox) { s.MemoryMB = 2000 }, nodes: []SandboxNode{strong, other}, node: "strong", tier: "gvisor"},
		{name: "full", isolation: "best-available", change: func(s *Sandbox) { s.MemoryMB = 9000 }, nodes: []SandboxNode{weak, strong}, reason: SandboxNoNode},
		{name: "not lower when the best one is full", isolation: "best-available", change: func(s *Sandbox) { s.MemoryMB = 5000 }, nodes: []SandboxNode{weak, strong}, reason: SandboxNoNode},
		{name: "lower when it was allowed", isolation: "allow-container", change: func(s *Sandbox) { s.MemoryMB = 5000 }, nodes: []SandboxNode{weak, strong}, node: "weak", tier: "container"},
		{name: "the one with processors", isolation: "require-gvisor", change: func(s *Sandbox) { s.CPU = 9 }, nodes: []SandboxNode{strong, other}, reason: SandboxNoNode},
		{name: "none", isolation: "best-available", nodes: []SandboxNode{old, paused}, reason: SandboxNoNode},
	} {
		t.Run(test.name, func(t *testing.T) {
			sandbox := Sandbox{Isolation: test.isolation, MemoryMB: 512, EgressMode: "restricted"}
			if test.change != nil {
				test.change(&sandbox)
			}
			before := slices.Clone(test.nodes)
			node, tier, err := ChooseSandboxNode(test.nodes, sandbox, test.hosted)
			var problem *SandboxProblem
			choices, _ := ExplainSandboxNode(test.nodes, sandbox, test.hosted)
			for _, it := range choices {
				if it.Reason == "" || it.Chosen != (test.reason == 0 && it.ID == test.node) {
					t.Errorf("why: %+v", it)
				}
			}
			if test.reason != 0 {
				if !errors.As(err, &problem) || problem.Reason != test.reason || problem.Message == "" {
					t.Fatalf("err = %v, want the reason %d", err, test.reason)
				}
				return
			}
			if err != nil || node.ID != test.node || tier != test.tier {
				t.Errorf("%s %s %v, want %s %s", node.ID, tier, err, test.node, test.tier)
			}
			if !slices.EqualFunc(before, test.nodes, func(a, b SandboxNode) bool { return a.ID == b.ID }) {
				t.Error("it changed the list")
			}
		})
	}
}

func TestSandboxEgress(t *testing.T) {
	good, private, err := NormalizeSandboxEgress([]string{" Example.com ", "*.pypi.org:443", "example.com", "8.8.8.8", "203.0.113.0/24:80", "0.0.0.0/0:443", "192.168.1.20:11434"})
	if err != nil || strings.Join(good, " ") != "example.com *.pypi.org:443 8.8.8.8 203.0.113.0/24:80 0.0.0.0/0:443 192.168.1.20:11434" || strings.Join(private, " ") != "192.168.1.20:11434" {
		t.Errorf("%q %q %v", good, private, err)
	}
	for text, want := range map[string]string{
		"":                        "is not a name",
		"localhost":               "is not a name",
		"*":                       "is not a name",
		"example.com:0":           "is not a name",
		"example.com:99999":       "is not a name",
		"example.com:80 accept":   "is not a name",
		"x.com/24":                "is not a name",
		"::1":                     "is not a name",
		"192.168.1.20":            "private network",
		"192.168.1.0/24:80":       "private network",
		"100.64.3.4":              "private network",
		"128.0.0.0/1:80":          "cannot be opened",
		"127.0.0.1:8080":          "cannot be opened",
		"169.254.169.254:80":      "cannot be opened",
		"0.0.0.0:80":              "cannot be opened",
		strings.Repeat("a.", 200): "is not a name",
	} {
		if _, _, err := NormalizeSandboxEgress([]string{text}); err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, ErrInvalidSandbox) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

func TestSandboxVariables(t *testing.T) {
	if err := CheckSandboxVariables(map[string]string{"A_1": "x\ny"}, nil); err != nil {
		t.Error(err)
	}
	for _, bad := range []map[string]string{{"A=B": ""}, {"": ""}, {"1A": ""}, {"A": "\x00"}, {"A": strings.Repeat("x", 200<<10)}} {
		if CheckSandboxVariables(bad) == nil {
			t.Errorf("%.40v is good", bad)
		}
	}
}
