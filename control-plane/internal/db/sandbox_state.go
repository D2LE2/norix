package db

import "slices"

// The states of a sandbox (#386, docs/user/sandbox-lifecycle.md). The state is also what somebody asked for:
// a node runs the ones that are creating or running, saves the memory of the ones that are pausing or paused, keeps stopped the ones that are stopping, stopped or
// failed, and has nothing of the others.
const (
	SandboxCreating = "creating"
	SandboxRunning  = "running"
	SandboxPausing  = "pausing"
	SandboxPaused   = "paused"
	SandboxStopping = "stopping"
	SandboxStopped  = "stopped"
	SandboxFailed   = "failed"
	SandboxExpired  = "expired"
	SandboxDeleted  = "deleted"
)

// sandboxMoves are the changes that make sense. Everything else is ignored, so an order can arrive twice.
var sandboxMoves = map[string][]string{
	SandboxCreating: {SandboxRunning, SandboxStopping, SandboxFailed, SandboxExpired, SandboxDeleted},
	SandboxRunning:  {SandboxPausing, SandboxStopping, SandboxFailed, SandboxExpired, SandboxDeleted},
	// When it cannot be paused, it goes on.
	SandboxPausing:  {SandboxPaused, SandboxRunning, SandboxStopping, SandboxFailed, SandboxExpired, SandboxDeleted},
	SandboxPaused:   {SandboxCreating, SandboxStopping, SandboxFailed, SandboxExpired, SandboxDeleted},
	SandboxStopping: {SandboxStopped, SandboxFailed, SandboxExpired, SandboxDeleted},
	SandboxStopped:  {SandboxCreating, SandboxExpired, SandboxDeleted},
	SandboxFailed:   {SandboxCreating, SandboxExpired, SandboxDeleted},
	SandboxExpired:  {SandboxDeleted},
	SandboxDeleted:  {},
}

// SandboxRestarting is not a state: a node says it of one that was running, ended, and is starting again (#802).
const SandboxRestarting = "restarting"

func SandboxCanMove(from, to string) bool { return slices.Contains(sandboxMoves[from], to) }

// sandboxesThatMove are the states from which a sandbox can go to this one.
func sandboxesThatMove(to string) (from []string) {
	for state := range sandboxMoves {
		if SandboxCanMove(state, to) {
			from = append(from, state)
		}
	}
	return from
}

// SandboxStatus is the word of 1.0.0 for a state. Its clients still read it.
func SandboxStatus(state string) string {
	switch state {
	case SandboxCreating:
		return "pending"
	case SandboxRunning:
		return "ready"
	case SandboxDeleted:
		return "destroyed"
	}
	return state
}

// SandboxWanted is what the node has to do: run, pause, stop, or nothing at all ("").
func SandboxWanted(state string) string {
	switch state {
	case SandboxCreating, SandboxRunning:
		return "run"
	case SandboxPausing, SandboxPaused:
		return "pause"
	case SandboxStopping, SandboxStopped, SandboxFailed:
		return "stop"
	}
	return ""
}

// Tiers of isolation (ADR-010), from weak to strong.
const (
	SandboxTierContainer = "container"
	SandboxTierGVisor    = "gvisor"
	SandboxTierMicroVM   = "microvm"
)
