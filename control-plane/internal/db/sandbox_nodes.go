package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxReason is why a request about a sandbox cannot be done. They have the numbers of SandboxErrorReason
// in proto/v1/sandbox.proto.
type SandboxReason int32

const (
	SandboxInvalid       SandboxReason = 1
	SandboxNotFound      SandboxReason = 2
	SandboxQuota         SandboxReason = 3
	SandboxNoNode        SandboxReason = 4
	SandboxIsolation     SandboxReason = 5
	SandboxNodeOffline   SandboxReason = 6
	SandboxNotRunning    SandboxReason = 7
	SandboxFileError     SandboxReason = 8
	SandboxUnsupported   SandboxReason = 9
	SandboxStart         SandboxReason = 10
	SandboxPolicyRefuses SandboxReason = 11
)

// SandboxProblem says it to a person, and its reason to a program.
type SandboxProblem struct {
	Reason  SandboxReason
	Message string
}

func (p *SandboxProblem) Error() string { return p.Message }

func SandboxProblemf(reason SandboxReason, format string, args ...any) error {
	return &SandboxProblem{reason, fmt.Sprintf(format, args...)}
}

// What a person can ask about the isolation (ADR-010).
const (
	SandboxBestAvailable  = "best-available"
	SandboxRequireGVisor  = "require-gvisor"
	SandboxRequireMicroVM = "require-microvm"
	SandboxAllowContainer = "allow-container"
)

// SandboxTiers are the ones that a sandbox accepts, the best one first. It never gets another one.
func SandboxTiers(isolation string, hosted bool) []string {
	switch {
	case isolation == SandboxRequireMicroVM:
		return []string{SandboxTierMicroVM}
	case isolation == SandboxRequireGVisor:
		return []string{SandboxTierGVisor}
	case isolation == SandboxBestAvailable && hosted:
		return []string{SandboxTierMicroVM, SandboxTierGVisor}
	}
	return []string{SandboxTierMicroVM, SandboxTierGVisor, SandboxTierContainer}
}

// SandboxNode is what the choice of a node needs to know.
type SandboxNode struct {
	ID, Name   string
	Tiers      []string
	Network    bool
	Models     bool // Its agent knows how to count what a model uses.
	Recordings bool // Its agent knows how to record what a sandbox writes.
	Sessions   bool // Its agent knows how to join the ones of a session.
	Usable     bool // Online and not paused.
	Used       int  // Sandboxes that it has.
	FreeMB     int64
	FreeCPU    int32 // Of the ones that it can promise: more than it has.
	KeepMB     int64 // A quarter of all: a batch leaves it for the rest.
	KeepCPU    int32
}

// SandboxChoice is why a node was chosen, or not.
type SandboxChoice struct {
	SandboxNode
	Chosen bool
	Tier   string
	Reason string
}

func (s Sandbox) needsNetwork() bool {
	return s.EgressMode == "open" || len(s.EgressAllow) > 0 || len(s.Credentials) > 0 || s.ModelID != "" || s.SessionID != ""
}

func (n SandboxNode) best(tiers []string) string {
	for _, tier := range tiers {
		if slices.Contains(n.Tiers, tier) {
			return tier
		}
	}
	return ""
}

func (n SandboxNode) full(sandbox Sandbox) string {
	if sandbox.Spare {
		n.FreeMB, n.FreeCPU = n.FreeMB-n.KeepMB, n.FreeCPU-n.KeepCPU
	}
	switch {
	case n.FreeMB < int64(sandbox.MemoryMB):
		return fmt.Sprintf("%d MB of memory are free, and %d are needed", max(n.FreeMB, 0), sandbox.MemoryMB)
	case n.FreeCPU < sandbox.CPU:
		return fmt.Sprintf("%d processors are free, and %d are needed", max(n.FreeCPU, 0), sandbox.CPU)
	}
	return ""
}

const oldSessionAgent = "its agent is from before the sessions: update it"

const oldRecordingAgent = "its agent is from before the recordings: update it"

const oldModelAgent = "its agent is from before the models: update it"

// ChooseSandboxNode returns the node and the isolation for a sandbox: first the best isolation, then the node
// with fewer sandboxes. The error says what is missing.
func ChooseSandboxNode(nodes []SandboxNode, sandbox Sandbox, hosted bool) (SandboxNode, string, error) {
	choices, err := ExplainSandboxNode(nodes, sandbox, hosted)
	for _, it := range choices {
		if it.Chosen {
			return it.SandboxNode, it.Tier, nil
		}
	}
	return SandboxNode{}, "", err
}

// ExplainSandboxNode is the same, with what it thought of each node (#411).
func ExplainSandboxNode(nodes []SandboxNode, sandbox Sandbox, hosted bool) ([]SandboxChoice, error) {
	tiers := SandboxTiers(sandbox.Isolation, hosted)
	choices := make([]SandboxChoice, len(nodes))
	var usable, isolated, open []int
	for i, node := range nodes {
		it := &choices[i]
		it.SandboxNode, it.Tier = node, node.best(tiers)
		switch {
		case !node.Usable:
			it.Reason = "it is not connected, or it is paused"
			continue
		case len(node.Tiers) == 0:
			it.Reason = "it cannot run sandboxes: it needs Docker and a current agent"
			continue
		}
		usable = append(usable, i)
		if it.Tier == "" {
			it.Reason = "it has only " + strings.Join(node.Tiers, " and ") + ", and that is not enough isolation"
			continue
		}
		isolated = append(isolated, i)
		if sandbox.needsNetwork() && !node.Network {
			it.Reason = "it cannot limit the internet of a sandbox"
			continue
		}
		if sandbox.ModelID != "" && !node.Models {
			it.Reason = oldModelAgent
			continue
		}
		if sandbox.SessionID != "" && !node.Sessions {
			it.Reason = oldSessionAgent
			continue
		}
		if sandbox.Record && !node.Recordings {
			it.Reason = oldRecordingAgent
			continue
		}
		open = append(open, i)
	}
	switch {
	case len(usable) == 0:
		return choices, SandboxProblemf(SandboxNoNode, "no node can run sandboxes now: connect a server with Docker in Nodes, or resume one that is paused")
	case len(isolated) == 0 && sandbox.Isolation == SandboxRequireMicroVM:
		return choices, SandboxProblemf(SandboxIsolation, "no node can run a micro-VM, and this sandbox needs one: a node needs KVM and the hypervisor of Norix, or ask for require-gvisor")
	case len(isolated) == 0:
		return choices, SandboxProblemf(SandboxIsolation, "no node has gVisor, and this sandbox needs it: install gVisor on a node, or ask for allow-container if you trust the code")
	case len(open) == 0 && sandbox.ModelID != "" && slices.ContainsFunc(choices, func(it SandboxChoice) bool { return it.Reason == oldModelAgent }):
		return choices, SandboxProblemf(SandboxNoNode, "no node can use a model for a sandbox: update its agent in Nodes")
	case len(open) == 0 && sandbox.SessionID != "" && slices.ContainsFunc(choices, func(it SandboxChoice) bool { return it.Reason == oldSessionAgent }):
		return choices, SandboxProblemf(SandboxNoNode, "no node can join sandboxes in a session: update its agent in Nodes")
	case len(open) == 0 && sandbox.Record && slices.ContainsFunc(choices, func(it SandboxChoice) bool { return it.Reason == oldRecordingAgent }):
		return choices, SandboxProblemf(SandboxNoNode, "no node can record a sandbox: update its agent in Nodes")
	case len(open) == 0:
		return choices, SandboxProblemf(SandboxNoNode, "no node can limit the internet of a sandbox: its agent has to run as a service of the server, with nftables installed")
	}
	level := func(i int) int { return slices.Index(tiers, choices[i].Tier) }
	strongest := level(slices.MinFunc(open, func(a, b int) int { return level(a) - level(b) }))
	best := -1
	for _, i := range open {
		it := &choices[i]
		// A node that is full is not a reason to give less isolation in silence.
		if sandbox.Isolation != SandboxAllowContainer && level(i) != strongest {
			it.Reason = "it has only " + it.Tier + ", and another node has " + tiers[strongest]
			continue
		}
		if it.Reason = it.full(sandbox); it.Reason != "" {
			continue
		}
		it.Reason = "it could take it, and another one is better: a stronger isolation, fewer sandboxes or more memory"
		if best < 0 || level(i) < level(best) || level(i) == level(best) && (it.Used < choices[best].Used || it.Used == choices[best].Used && it.FreeMB > choices[best].FreeMB) {
			best = i
		}
	}
	if best < 0 && sandbox.Spare {
		return choices, SandboxProblemf(SandboxNoNode, "it waits for room: a batch leaves a quarter of each node free, and it needs %d MB of memory and %d processors more", sandbox.MemoryMB, sandbox.CPU)
	}
	if best < 0 {
		return choices, SandboxProblemf(SandboxNoNode, "no node has room for this sandbox: it needs %d MB of free memory and %d processors", sandbox.MemoryMB, sandbox.CPU)
	}
	choices[best].Chosen, choices[best].Reason = true, "chosen"
	return choices, nil
}

// sandboxCPUPromise is NORIX_SANDBOX_CPU_FACTOR: how many processors of sandboxes a node can have for each one of
// its own. They share the time, and most of them wait most of the time. Memory is never promised twice.
func sandboxCPUPromise() int32 {
	if factor, err := strconv.ParseInt(os.Getenv("NORIX_SANDBOX_CPU_FACTOR"), 10, 32); err == nil && factor > 0 {
		return int32(min(factor, 1000))
	}
	return 16
}

func sandboxNodes(ctx context.Context, tx pgx.Tx, connected []string) ([]SandboxNode, error) {
	rows, err := tx.Query(ctx, `
		SELECT n.id::text, n.name, n.sandbox_tiers, n.sandbox_network, n.sandbox_models, n.sandbox_recordings, n.sandbox_sessions,
		       n.id::text = ANY($1) AND n.status = 'online' AND NOT n.cordoned AND NOT n.draining, COUNT(s.id), n.memory_total_mb / 4, GREATEST(n.cpu_cores, 1) * $2::int / 4,
		       LEAST(n.memory_free_mb, n.memory_total_mb - COALESCE(SUM(s.memory_mb) FILTER (WHERE s.state IN ('creating', 'running')), 0)),
		       (GREATEST(n.cpu_cores, 1) * $2::int - COALESCE(SUM(s.cpu) FILTER (WHERE s.state IN ('creating', 'running')), 0))::int
		FROM nodes n LEFT JOIN sandboxes s ON s.node_id = n.id AND s.state NOT IN ('expired', 'deleted')
		GROUP BY n.id ORDER BY n.name`, nonNil(connected), sandboxCPUPromise())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (n SandboxNode, err error) {
		return n, row.Scan(&n.ID, &n.Name, &n.Tiers, &n.Network, &n.Models, &n.Recordings, &n.Sessions, &n.Usable, &n.Used, &n.KeepMB, &n.KeepCPU, &n.FreeMB, &n.FreeCPU)
	})
}

// SandboxPlace says where a sandbox would start now, and what it thought of each node.
func SandboxPlace(ctx context.Context, pool *pgxpool.Pool, tenantID string, sandbox Sandbox, connected []string) (choices []SandboxChoice, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		nodes, err := sandboxNodes(ctx, tx, connected)
		if err != nil {
			return err
		}
		choices, err = ExplainSandboxNode(nodes, sandbox, HostedMode())
		return err
	})
	return choices, err
}

// nodesFor are the ones where this sandbox can be, for what it starts from and who it works with. It also completes it.
func nodesFor(ctx context.Context, tx pgx.Tx, connected []string, sandbox *Sandbox) ([]SandboxNode, error) {
	nodes, err := sandboxNodes(ctx, tx, connected)
	if err == nil && sandbox.SessionID != "" {
		nodes, err = nodesOfSession(ctx, tx, nodes, sandbox)
	}
	if err == nil && sandbox.SnapshotID != "" {
		nodes, err = nodesOfSnapshot(ctx, tx, nodes, sandbox)
	}
	if err == nil && len(sandbox.Volumes) > 0 {
		nodes, err = nodesOfVolumes(ctx, tx, nodes, sandbox)
	}
	return nodes, err
}

// CreateSandboxOnNode chooses among the connected nodes and saves the sandbox. The caller has to tell the node.
func CreateSandboxOnNode(ctx context.Context, pool *pgxpool.Pool, tenantID string, sandbox Sandbox, secrets map[string]string, connected []string) (item Sandbox, err error) {
	encrypted, err := encodeEnvironmentJSON(secrets)
	if err != nil {
		return Sandbox{}, err
	}
	sandbox.secrets = string(encrypted)
	if sandbox.credentialValues, err = credentialValues(sandbox.Credentials); err != nil {
		return Sandbox{}, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// One at a time in the organization, or two of them could take the same memory.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		nodes, err := nodesFor(ctx, tx, connected, &sandbox)
		if err != nil {
			return err
		}
		// The name of a finished sandbox is free.
		if _, err := tx.Exec(ctx, `DELETE FROM sandboxes WHERE project_id = $1::uuid AND name = $2 AND state IN ('deleted', 'expired')`,
			sandbox.ProjectID, sandbox.Name); err != nil {
			return err
		}
		ready, found, err := takePrepared(ctx, tx, nodes, sandbox)
		if err != nil {
			return nameTaken(err, sandbox.Name)
		}
		if found {
			item = ready
			return nil
		}
		node, tier, err := ChooseSandboxNode(nodes, sandbox, HostedMode())
		var problem *SandboxProblem
		if errors.As(err, &problem) && problem.Reason == SandboxNoNode && !sandbox.Spare {
			if made, roomErr := makeRoom(ctx, tx); roomErr != nil {
				return roomErr
			} else if made {
				if nodes, roomErr = nodesFor(ctx, tx, connected, &sandbox); roomErr != nil {
					return roomErr
				}
				node, tier, err = ChooseSandboxNode(nodes, sandbox, HostedMode())
			}
		}
		if err != nil {
			return err
		}
		sandbox.NodeID, sandbox.Tier = node.ID, tier
		item, err = insertSandbox(ctx, tx, tenantID, sandbox, time.Now().UTC().Add(time.Duration(sandbox.TTLSeconds)*time.Second))
		return err
	})
	return item, err
}

// WantedSandbox is what the agent has to have (agent/src/sandbox.rs).
type WantedSandbox struct {
	ID          string            `json:"id"`
	Generation  int64             `json:"generation"`
	Fresh       bool              `json:"fresh"`
	Restore     bool              `json:"restore,omitempty"` // It goes back to its snapshot (#487).
	Want        string            `json:"want"`
	Tier        string            `json:"tier"`
	Image       string            `json:"image"`
	Pull        bool              `json:"pull,omitempty"`
	CPU         int32             `json:"cpu"`
	MemoryMB    int32             `json:"memory_mb"`
	DiskMB      int32             `json:"disk_mb"`
	Env         map[string]string `json:"env"`
	Secrets     map[string]string `json:"secrets"`
	EgressMode  string            `json:"egress_mode"`
	EgressAllow []string          `json:"egress_allow"`
	ExpiresAt   int64             `json:"expires_at"`
	Identity    bool              `json:"identity"`
	Snapshot    string            `json:"snapshot,omitempty"`
	Volumes     []SandboxMount    `json:"volumes,omitempty"`
	Credentials []NodeCredential  `json:"credentials,omitempty"`
	Model       bool              `json:"model,omitempty"`

	HoldAddresses []string `json:"hold_addresses,omitempty"`

	Session     string `json:"session,omitempty"`
	SessionName string `json:"session_name,omitempty"`
}

// WantedSandboxes is the complete list of a node. With an error the caller must not send anything: what is not
// in the list is removed.
func WantedSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (wanted []WantedSandbox, err error) {
	wanted = []WantedSandbox{}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		items, err := querySandboxes(ctx, tx, `WHERE s.node_id = $1::uuid AND s.state NOT IN ('expired', 'deleted') AND s.expires_at > NOW() ORDER BY s.created_at`, nodeID)
		if err != nil {
			return err
		}
		if err := withHolds(ctx, tx, items); err != nil {
			return err
		}
		for _, item := range items {
			secrets, err := decodeEnvironmentJSON(item.secrets)
			if err != nil { // It goes on without them, and the others of the node have their list.
				slog.Error("the secrets of a sandbox were saved with another key of the panel", "sandbox_id", item.ID, "error", err)
			}
			if item.IdentityAudience != "" {
				if item.Env == nil {
					item.Env = map[string]string{}
				}
				item.Env["NORIX_IDENTITY_TOKEN_FILE"] = IdentityFile
			}
			for name, value := range ModelVariables(item.ModelProvider) {
				if item.Env[name] == "" && !slices.Contains(item.SecretNames, name) {
					if item.Env == nil {
						item.Env = map[string]string{}
					}
					item.Env[name] = value
				}
			}
			image, snapshot := sandboxImageForTemplate(item.Template), item.SnapshotID
			if snapshot != "" && item.Tier != SandboxTierMicroVM {
				image, snapshot = "norix-snapshot:"+snapshot, "" // agent/src/sandbox.rs makes it.
			}
			credentials, err := openCredentials(item)
			if err != nil {
				slog.Error("the credentials of a sandbox were saved with another key of the panel", "sandbox_id", item.ID, "error", err)
			}
			its, err := nodeCredentials(ctx, tx, item, credentials)
			if err != nil {
				return err
			}
			wanted = append(wanted, WantedSandbox{
				Credentials: its, HoldAddresses: item.HoldAddresses, Model: item.ModelID != "",
				Session: item.SessionID, SessionName: item.SessionName,
				Snapshot: snapshot, Volumes: item.Volumes,
				Identity: item.IdentityAudience != "",
				ID:       item.ID, Generation: item.Generation, Fresh: item.State == SandboxCreating && item.Generation == 1,
				Restore: item.State == SandboxCreating && item.Generation == item.restoreGeneration,
				Want:    SandboxWanted(item.State), Tier: item.Tier, Image: image,
				// From its registry, and never one that the node has for an app of somebody.
				Pull: snapshot == "" && item.SnapshotID == "" && strings.HasPrefix(item.Template, SandboxImagePrefix),
				CPU:  item.CPU, MemoryMB: item.MemoryMB, DiskMB: item.DiskMB, Env: item.Env, Secrets: secrets,
				EgressMode: item.EgressMode, EgressAllow: item.EgressAllow, ExpiresAt: item.ExpiresAt.Unix(),
			})
		}
		return nil
	})
	return wanted, err
}

// ReportSandbox saves what a node says of one of its sandboxes. A report of a start before the last one does not
// count, and one that the state does not expect changes nothing.
func ReportSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, sandboxID string, generation int64, state, message string) error {
	if state == SandboxRestarting {
		return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			// With another generation, what the node said before of this one does not count, and it is not a new one.
			_, err := tx.Exec(ctx, `UPDATE sandboxes SET state = 'creating', state_message = $4, pool_ready = FALSE, generation = generation + 1, updated_at = NOW()
				WHERE id::text = $1 AND node_id = $2::uuid AND generation = $3 AND state = 'running'`, sandboxID, nodeID, generation, truncateText(message, 500))
			return err
		})
	}
	if !slices.Contains([]string{SandboxRunning, SandboxPaused, SandboxStopped, SandboxFailed}, state) {
		return nil
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE sandboxes SET state = $4, state_message = $5, pool_ready = $4 = 'running', updated_at = NOW(),
				last_active_at = CASE WHEN $4 = 'running' THEN NOW() ELSE last_active_at END
			WHERE id::text = $1 AND node_id = $2::uuid AND generation = $3 AND state = ANY($6)`,
			sandboxID, nodeID, generation, state, truncateText(message, 500), sandboxesThatMove(state))
		return err
	})
}

func truncateText(text string, most int) string {
	if len(text) <= most {
		return text
	}
	return strings.ToValidUTF8(text[:most], "")
}

// SetNodeSandboxes saves what a node can run. Its agent says it each time that it connects.
func SetNodeSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, tiers []string, gvisor, problem string, network, models, holds, recordings, restores, sessions bool) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE nodes SET sandbox_tiers = $2, gvisor_version = $3, sandbox_network = $4, sandbox_problem = $5, sandbox_models = $6, sandbox_holds = $7, sandbox_recordings = $8, sandbox_restores = $9, sandbox_sessions = $10 WHERE id = $1::uuid`,
			nodeID, nonNil(tiers), truncateText(gvisor, 80), network, truncateText(problem, 500), models, holds, recordings, restores, sessions)
		return err
	})
}

// TouchSandbox says that somebody uses it.
func TouchSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandboxes SET last_active_at = NOW() WHERE id::text = $1`, sandboxID)
		return err
	})
}

// StopIdleSandboxes stops the ones that nobody used for their time.
func StopIdleSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string) (count int64, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE sandboxes SET state = CASE idle_action WHEN 'pause' THEN 'pausing' ELSE 'stopping' END, state_message = 'nobody used it', pool_ready = FALSE, updated_at = NOW(),
				generation = generation + CASE idle_action WHEN 'pause' THEN 1 ELSE 0 END
			WHERE state = 'running' AND node_id IS NOT NULL AND idle_timeout_seconds > 0
			  AND last_active_at < NOW() - idle_timeout_seconds * INTERVAL '1 second'`)
		count = tag.RowsAffected()
		return err
	})
	return count, err
}

// ExtendSandbox moves its end to that many seconds from now.
func ExtendSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, seconds int32) (item Sandbox, err error) {
	if seconds < 1 || seconds > MaxSandboxTTLSeconds {
		return Sandbox{}, fmt.Errorf("%w: ttl_seconds must be between 1 and %d", ErrInvalidSandbox, MaxSandboxTTLSeconds)
	}
	return changeSandbox(ctx, pool, tenantID, sandboxID, `ttl_seconds = $2::int, expires_at = LEAST(NOW() + $2::int * INTERVAL '1 second', (SELECT expires_at FROM sandbox_sessions WHERE id = sandboxes.session_id))`, seconds)
}

func SetSandboxEgress(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID, mode string, allow []string) (Sandbox, error) {
	return changeSandbox(ctx, pool, tenantID, sandboxID,
		// The end of an installation must not bring the old addresses back.
		`egress_mode = $2, egress_allow = $3::jsonb, agent_allow = CASE WHEN agent_allow IS NULL THEN NULL ELSE $3::jsonb END`, mode, nonNil(allow))
}

// ChangeSandboxPorts changes the list with the row locked: two changes at once do not undo each other.
func ChangeSandboxPorts(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, change func([]SandboxPort) ([]SandboxPort, error)) (item Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM sandboxes WHERE id::text = $1 FOR UPDATE`, sandboxID); err != nil {
			return err
		}
		if item, err = oneSandbox(ctx, tx, sandboxID); err != nil {
			return err
		}
		ports, err := change(item.Ports)
		if err != nil {
			return err
		}
		if ports == nil {
			ports = []SandboxPort{}
		}
		if err := setSandboxDomains(ctx, tx, item, ports); err != nil {
			return err
		}
		item.Ports = ports
		_, err = tx.Exec(ctx, `UPDATE sandboxes SET ports = $2, updated_at = NOW() WHERE id::text = $1`, sandboxID, ports)
		return err
	})
	return item, err
}

func changeSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID, set string, args ...any) (item Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE sandboxes SET `+set+`, updated_at = NOW()
			WHERE id::text = $1 AND state NOT IN ('expired', 'deleted') AND expires_at > NOW()`, append([]any{sandboxID}, args...)...); err != nil {
			return err
		}
		item, err = oneSandbox(ctx, tx, sandboxID)
		return err
	})
	return item, err
}

var (
	sandboxLabel    = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$`)
	sandboxVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// The panel, the nodes and the data of the cloud are in one of these, or the agent closes them.
	sandboxNever   = prefixes("0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "192.0.0.0/24", "198.18.0.0/15", "224.0.0.0/3")
	sandboxPrivate = prefixes("10.0.0.0/8", "100.64.0.0/10", "172.16.0.0/12", "192.168.0.0/16")
)

func prefixes(texts ...string) (out []netip.Prefix) {
	for _, text := range texts {
		out = append(out, netip.MustParsePrefix(text))
	}
	return out
}

// NormalizeSandboxEgress checks the addresses that a sandbox can reach, and says which ones are in a private
// network: only one address with its port can be.
func NormalizeSandboxEgress(allow []string) (out, private []string, err error) {
	if allow, err = openPresets(allow); err != nil {
		return nil, nil, err
	}
	if len(allow) > 100 {
		return nil, nil, fmt.Errorf("%w: at most 100 addresses", ErrInvalidSandbox)
	}
	for _, text := range allow {
		text = strings.ToLower(strings.TrimSpace(text))
		host, port, hasPort := strings.Cut(text, ":")
		if number, err := strconv.ParseUint(port, 10, 16); hasPort && (err != nil || number == 0) {
			return nil, nil, fmt.Errorf("%w: %q is not a name, an IPv4 address or a range, with a port after \":\" if you want", ErrInvalidSandbox, text)
		}
		if prefix, ok := parseIPv4(host); ok {
			overlaps := func(p netip.Prefix) bool { return p.Overlaps(prefix) }
			if prefix.Bits() > 0 && slices.ContainsFunc(sandboxNever, overlaps) {
				return nil, nil, fmt.Errorf("%w: %s cannot be opened: it belongs to the server or its cloud", ErrInvalidSandbox, text)
			}
			if prefix.Bits() > 0 && slices.ContainsFunc(sandboxPrivate, overlaps) {
				if prefix.Bits() != 32 || !hasPort {
					return nil, nil, fmt.Errorf("%w: %s is in a private network: open one address with its port, such as 192.168.1.20:11434", ErrInvalidSandbox, text)
				}
				private = append(private, text)
			}
		} else if !sandboxDomain(host) {
			return nil, nil, fmt.Errorf("%w: %q is not a name, an IPv4 address or a range, with a port after \":\" if you want", ErrInvalidSandbox, text)
		}
		if !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	return out, private, nil
}

// sandboxDomain says if it is like example.com or *.example.com.
func sandboxDomain(host string) bool {
	name := strings.TrimPrefix(host, "*.")
	labels := strings.Split(name, ".")
	return len(name) <= 253 && len(labels) > 1 && !slices.ContainsFunc(labels, func(label string) bool {
		return len(label) > 63 || !sandboxLabel.MatchString(label)
	})
}

func parseIPv4(text string) (netip.Prefix, bool) {
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		address, err := netip.ParseAddr(text)
		if err != nil {
			return netip.Prefix{}, false
		}
		prefix = netip.PrefixFrom(address, address.BitLen())
	}
	return prefix.Masked(), prefix.Addr().Is4()
}

// normalizeOnNode checks what only a sandbox of a node has.
func normalizeOnNode(sandbox Sandbox) (Sandbox, error) {
	switch sandbox.Isolation {
	case "":
		sandbox.Isolation = SandboxBestAvailable
	case SandboxBestAvailable, SandboxRequireGVisor, SandboxRequireMicroVM, SandboxAllowContainer:
	default:
		return Sandbox{}, fmt.Errorf("%w: isolation must be best-available, require-gvisor, require-microvm or allow-container", ErrInvalidSandbox)
	}
	switch sandbox.IdleAction {
	case "", "stop":
		sandbox.IdleAction = "stop"
	case "pause":
		if sandbox.IdleSeconds == 0 {
			return Sandbox{}, fmt.Errorf("%w: idle_action needs an idle_timeout_seconds", ErrInvalidSandbox)
		}
		if sandbox.Isolation != SandboxRequireMicroVM {
			return Sandbox{}, fmt.Errorf("%w: only a micro-VM can pause with its programs: ask for the isolation require-microvm", ErrInvalidSandbox)
		}
	default:
		return Sandbox{}, fmt.Errorf("%w: idle_action must be stop or pause", ErrInvalidSandbox)
	}
	if sandbox.IdleSeconds != 0 && (sandbox.IdleSeconds < 60 || sandbox.IdleSeconds > MaxSandboxTTLSeconds) {
		return Sandbox{}, fmt.Errorf("%w: idle_timeout_seconds must be 0, or between 60 and %d", ErrInvalidSandbox, MaxSandboxTTLSeconds)
	}
	most := int32(sandboxDiskBytes() >> 20)
	if sandbox.DiskMB == 0 {
		sandbox.DiskMB = most
	}
	if sandbox.DiskMB < 16 || sandbox.DiskMB > most {
		return Sandbox{}, fmt.Errorf("%w: disk_mb must be between 16 and %d", ErrInvalidSandbox, most)
	}
	if len(sandbox.EgressAllow) > 0 && sandbox.EgressMode != "restricted" {
		return Sandbox{}, fmt.Errorf("%w: egress_allow needs the egress_mode restricted", ErrInvalidSandbox)
	}
	mounts, err := normalizeMounts(sandbox.Volumes)
	if err != nil {
		return Sandbox{}, err
	}
	sandbox.Volumes = mounts
	if len(sandbox.Credentials) > 0 {
		if sandbox.Credentials, err = normalizeCredentials(sandbox.Credentials, nil); err != nil {
			return Sandbox{}, err
		}
	}
	allow, _, err := NormalizeSandboxEgress(sandbox.EgressAllow)
	sandbox.EgressAllow = allow
	return sandbox, err
}

// CheckSandboxVariables is for the variables and the secrets of a sandbox or a command.
func CheckSandboxVariables(maps ...map[string]string) error {
	size := 0
	for _, variables := range maps {
		for name, value := range variables {
			if len(name) > 128 || !sandboxVariable.MatchString(name) {
				return fmt.Errorf("%w: %q is not a name for a variable", ErrInvalidSandbox, name)
			}
			if strings.ContainsRune(value, 0) {
				return fmt.Errorf("%w: the variable %s has a character that cannot be there", ErrInvalidSandbox, name)
			}
			// As it travels to the node: some characters need six bytes.
			encoded, _ := json.Marshal(value)
			size += len(name) + len(encoded)
		}
	}
	if size > 128<<10 {
		return fmt.Errorf("%w: the variables have more than 128 KiB together", ErrInvalidSandbox)
	}
	return nil
}

// HasSandboxNode says if one of the connected nodes can run sandboxes.
func HasSandboxNode(ctx context.Context, pool *pgxpool.Pool, tenantID string, connected []string) (found bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id::text = ANY($1) AND sandbox_tiers <> '{}' AND NOT cordoned)`, nonNil(connected)).Scan(&found)
	})
	return found, err
}

// CheckSandboxNetwork fails when the place of a sandbox cannot do what its network needs.
func CheckSandboxNetwork(ctx context.Context, pool *pgxpool.Pool, tenantID string, item Sandbox) error {
	if item.NodeID == "" {
		return SandboxProblemf(SandboxUnsupported, "the network of a sandbox on the server of the panel cannot change: connect a node and create it again")
	}
	if !item.needsNetwork() {
		return nil
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var network bool
		if err := tx.QueryRow(ctx, `SELECT sandbox_network FROM nodes WHERE id = $1::uuid`, item.NodeID).Scan(&network); err != nil {
			return err
		}
		if !network {
			return SandboxProblemf(SandboxUnsupported, "the node %s cannot limit the internet of a sandbox: its agent has to run as a service of the server, with nftables installed", item.NodeName)
		}
		return nil
	})
}

// SandboxForPort finds a sandbox for a visitor, who has no organization. The id has no hyphens.
func SandboxForPort(ctx context.Context, systemPool *pgxpool.Pool, id string) (Sandbox, error) {
	rows, err := systemPool.Query(ctx, `SELECT `+sandboxColumns+` FROM sandboxes s WHERE s.id = $1::uuid AND s.state = 'running' AND s.expires_at > NOW()`, id)
	if err != nil {
		return Sandbox{}, err
	}
	item, err := pgx.CollectExactlyOneRow(rows, scanSandbox)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrSandboxNotFound
	}
	return item, err
}

// SandboxAgentInstalled closes what only the installation needed.
func SandboxAgentInstalled(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (Sandbox, error) {
	return changeSandbox(ctx, pool, tenantID, sandboxID, `egress_allow = COALESCE(agent_allow, egress_allow), agent_allow = NULL`)
}
