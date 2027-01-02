package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HoldRules are part of a policy: what a sandbox can only do after a person says yes (#490). No answer is a no.
type HoldRules struct {
	Addresses   []string `json:"addresses"`   // Names that its programs look for, as in egress_allow.
	Credentials []string `json:"credentials"` // Hosts of the keys that the node adds (#435).
	Commands    []string `json:"commands"`    // Parts of a command, where * is anything.
}

func (r HoldRules) empty() bool { return len(r.Addresses)+len(r.Credentials)+len(r.Commands) == 0 }

// SandboxHold is one time that a sandbox waits, or waited.
type SandboxHold struct {
	ID, ProjectID, SandboxID, SandboxName string
	Kind, What, Detail                    string
	AskedBy, State, AnsweredBy            string
	CreatedAt, Until                      time.Time
}

const (
	HoldAddress    = "address"
	HoldCredential = "credential"
	HoldCommand    = "command"

	HoldPending  = "pending"
	HoldApproved = "approved"
	HoldDenied   = "denied"
	HoldExpired  = "expired"
	HoldNone     = "none" // No rule asks for a person.

	// HoldTime is how long a question waits. Then it is a no.
	HoldTime = 10 * time.Minute
	// After a no, the same question is not asked again until this time.
	holdDenied      = 10 * time.Minute
	holdApproved    = time.Hour
	MostHoldMinutes = 24 * 60
	mostHolds       = 20 // That wait, of one sandbox: it cannot hide one among thousands.
	mostHoldText    = 8 << 10
)

var onlyText = strings.NewReplacer("<", "‹", ">", "›", "@", "(at)", "\n", " ", "\r", " ")

func normalizeHolds(r HoldRules) (HoldRules, error) {
	bad := func(format string, args ...any) (HoldRules, error) {
		return r, fmt.Errorf("%w: "+format, append([]any{ErrInvalidSandbox}, args...)...)
	}
	allow, private, err := NormalizeSandboxEgress(r.Addresses)
	if err != nil {
		return r, err
	}
	for _, address := range allow {
		host, _, _ := strings.Cut(address, ":")
		if _, ok := parseIPv4(host); ok || len(private) > 0 {
			return bad("only a name can wait for a person, such as *.example.com, and not %s", address)
		}
	}
	r.Addresses = allow
	if len(r.Credentials) > 100 || len(r.Commands) > 100 {
		return bad("at most 100 of each")
	}
	for i, host := range r.Credentials {
		if host = CredentialName(strings.ToLower(strings.TrimSpace(host))); !sandboxDomain(host) {
			return bad("the host of a credential is a name like api.example.com, and not %q", r.Credentials[i])
		}
		r.Credentials[i] = host
	}
	for i, pattern := range r.Commands {
		if pattern = strings.Join(strings.Fields(pattern), " "); strings.Trim(pattern, "* ") == "" || len(pattern) > 200 {
			return bad("a command has some text, such as \"git push\" or \"rm -rf *\"")
		}
		r.Commands[i] = pattern
	}
	return r, nil
}

func matchesCommand(pattern, command string) bool {
	rest := strings.Join(strings.Fields(command), " ")
	for part := range strings.SplitSeq(pattern, "*") {
		at := strings.Index(rest, part)
		if at < 0 {
			return false
		}
		rest = rest[at+len(part):]
	}
	return true
}

func holdRules(ctx context.Context, tx pgx.Tx, projectID string) (all HoldRules, err error) {
	policies, err := sandboxPolicies(ctx, tx, `WHERE project_id IS NULL OR project_id::text = $1`, projectID)
	for _, p := range policies {
		if p.Holds != nil {
			all.Addresses = append(all.Addresses, p.Holds.Addresses...)
			all.Credentials = append(all.Credentials, p.Holds.Credentials...)
			all.Commands = append(all.Commands, p.Holds.Commands...)
		}
	}
	return all, err
}

// rule is the first one that is for this, or empty.
func (r HoldRules) rule(kind, what string) string {
	rules, match := r.Commands, matchesCommand
	switch kind {
	case HoldAddress:
		rules, match = r.Addresses, coversName
	case HoldCredential:
		rules, match = r.Credentials, coversName
	}
	at := slices.IndexFunc(rules, func(rule string) bool { return match(rule, what) })
	if at < 0 {
		return ""
	}
	return rules[at]
}

// coversName is without the port, which a name does not have when a program looks for it.
func coversName(rule, name string) bool {
	host, _, _ := strings.Cut(rule, ":")
	return covers(host, name)
}

// HoldAsk is a question. Mark has what the person does not see, such as what a command reads.
type HoldAsk struct {
	SandboxID, NodeID, Kind, What, Detail, Mark string
	Actor                                       AuditActor
}

func (ask HoldAsk) mark() string {
	text, _ := json.Marshal([]string{ask.Kind, ask.What, ask.Mark})
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

const holdColumns = `h.id::text, h.project_id::text, h.sandbox_id::text, s.name, h.kind, h.what, h.detail, h.asked_by,
	CASE WHEN h.state = 'pending' AND h.until <= NOW() THEN 'expired' WHEN h.state = 'used' THEN 'approved' ELSE h.state END, h.answered_by, h.created_at, h.until`

func queryHolds(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxHold, error) {
	rows, err := tx.Query(ctx, `SELECT `+holdColumns+` FROM sandbox_holds h JOIN sandboxes s ON s.id = h.sandbox_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SandboxHold])
}

// AskSandboxHold says how a question is, and asks it the first time. A yes for a command is for one time: this uses it.
func AskSandboxHold(ctx context.Context, pool *pgxpool.Pool, tenantID string, ask HoldAsk) (hold SandboxHold, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// One question at a time of each sandbox, or the same one could be asked twice.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('hold ' || $1))`, ask.SandboxID); err != nil {
			return err
		}
		item, err := oneSandbox(ctx, tx, ask.SandboxID)
		if err != nil {
			return err
		}
		if ask.NodeID != "" && (item.NodeID != ask.NodeID || item.State != SandboxRunning) {
			return ErrSandboxNotFound
		}
		rules, err := holdRules(ctx, tx, item.ProjectID)
		if err != nil {
			return err
		}
		ask.What = strings.ToValidUTF8(strings.ReplaceAll(ask.What, "\x00", ""), "?")
		rule := rules.rule(ask.Kind, ask.What)
		if rule == "" {
			hold.State = HoldNone
			return nil
		}
		if len(ask.What) > mostHoldText {
			return SandboxProblemf(SandboxPolicyRefuses, "APPROVAL_DENIED: a command that waits for a person can have %d characters, or nobody could read it whole", mostHoldText)
		}
		mark := ask.mark()
		found, err := queryHolds(ctx, tx, `WHERE h.sandbox_id = $1::uuid AND h.mark = $2 AND h.until > NOW() AND h.state <> 'used' ORDER BY h.created_at DESC LIMIT 1`, item.ID, mark)
		if err != nil {
			return err
		}
		if len(found) > 0 {
			hold = found[0]
			if hold.Kind == HoldCommand && hold.State == HoldApproved {
				_, err = tx.Exec(ctx, `UPDATE sandbox_holds SET state = 'used' WHERE id = $1::uuid`, hold.ID)
			}
			return err
		}
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_holds WHERE sandbox_id = $1::uuid AND state = 'pending' AND until > NOW()`, item.ID).Scan(&waiting); err != nil {
			return err
		}
		if waiting >= mostHolds {
			return SandboxProblemf(SandboxPolicyRefuses, "APPROVAL_DENIED: %d questions of this sandbox wait for a person already", waiting)
		}
		detail := truncateText(strings.ToValidUTF8(strings.ReplaceAll(ask.Detail, "\x00", ""), "?"), 500)
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO sandbox_holds (organization_id, project_id, sandbox_id, kind, what, detail, mark, asked_by, until)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, NOW() + make_interval(secs => $9)) RETURNING id::text`,
			tenantID, item.ProjectID, item.ID, ask.Kind, ask.What, detail, mark, ask.Actor.Email, HoldTime.Seconds()).Scan(&id); err != nil {
			return err
		}
		if found, err = queryHolds(ctx, tx, `WHERE h.id = $1::uuid`, id); err != nil {
			return err
		}
		hold = found[0]
		brief := ask.What
		if ask.Kind == HoldCommand {
			brief = "with " + rule // There can be a password in the rest, and this goes outside.
		}
		if err := writeAudit(ctx, tx, tenantID, "sandbox.hold_asked", "sandbox", item.ID, ask.Actor, map[string]string{"name": item.Name, "kind": ask.Kind, "wants": truncateText(brief, 500)}); err != nil {
			return err
		}
		return EnqueueNotification(ctx, tx, tenantID, item.ProjectID, "sandbox.waits", "sandbox.waits:"+id, map[string]string{
			"event": "sandbox.waits", "project_id": item.ProjectID, "sandbox_id": item.ID, "sandbox_name": item.Name, "hold_id": id, "kind": ask.Kind, "wants": truncateText(brief, 500),
			// A program wrote it: in a chat it is only text.
			"message": fmt.Sprintf("the sandbox %q waits for a yes: %s %s. In 10 minutes it is a no", item.Name, ask.Kind, onlyText.Replace(truncateText(brief, 300))),
		})
	})
	return hold, err
}

// ListSandboxHolds has the last ones, and first the ones that wait.
func ListSandboxHolds(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, waiting bool) (all []SandboxHold, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err = queryHolds(ctx, tx, `WHERE ($1 = '' OR h.sandbox_id::text = $1) AND (NOT $2 OR h.state = 'pending' AND h.until > NOW())
			ORDER BY h.state = 'pending' AND h.until > NOW() DESC, h.created_at DESC LIMIT 200`, sandboxID, waiting)
		return err
	})
	return all, err
}

// AnswerSandboxHold is the answer of a person. minutes is how long a yes is good; a command uses it once.
func AnswerSandboxHold(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, yes bool, minutes int32, token bool, actor AuditActor) (hold SandboxHold, err error) {
	length := time.Duration(minutes) * time.Minute
	switch {
	case minutes < 0 || minutes > MostHoldMinutes:
		return hold, fmt.Errorf("%w: a yes is good for between 1 and %d minutes", ErrInvalidSandbox, MostHoldMinutes)
	case !yes:
		length = holdDenied
	case minutes == 0:
		length = holdApproved
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err := queryHolds(ctx, tx, `WHERE h.id::text = $1 FOR UPDATE OF h`, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return SandboxProblemf(SandboxNotFound, "this question does not exist")
		}
		hold = found[0]
		if hold.State != HoldPending {
			return SandboxProblemf(SandboxNotFound, "this question is not waiting any more: %s", hold.State)
		}
		// The program that asked can have this same token.
		if hold.Kind == HoldCommand && token && yes {
			return SandboxProblemf(SandboxPolicyRefuses, "an access token cannot accept a command, because it could be the one that asked for it: sign in to the panel")
		}
		hold.State = map[bool]string{true: HoldApproved, false: HoldDenied}[yes]
		if _, err := tx.Exec(ctx, `UPDATE sandbox_holds SET state = $2, answered_by = $3, until = NOW() + make_interval(secs => $4) WHERE id = $1::uuid`, hold.ID, hold.State, actor.Email, length.Seconds()); err != nil {
			return err
		}
		wants := truncateText(hold.What, 500)
		if hold.Kind == HoldCommand {
			wants = hold.ID
		}
		hold.AnsweredBy, hold.Until = actor.Email, time.Now().Add(length)
		return writeAudit(ctx, tx, tenantID, "sandbox.hold_"+hold.State, "sandbox", hold.SandboxID, actor, map[string]string{"name": hold.SandboxName, "kind": hold.Kind, "wants": wants})
	})
	return hold, err
}

// withHolds adds to some sandboxes what their rules hold, and the addresses that a person opened for a time.
func withHolds(ctx context.Context, tx pgx.Tx, items []Sandbox) error {
	rules := map[string]HoldRules{}
	for i := range items {
		item := &items[i]
		if item.EgressMode != "restricted" {
			continue // Everything is open, or a person closed it.
		}
		its, ok := rules[item.ProjectID]
		if !ok {
			var err error
			if its, err = holdRules(ctx, tx, item.ProjectID); err != nil {
				return err
			}
			rules[item.ProjectID] = its
		}
		if len(its.Addresses) == 0 {
			continue
		}
		item.HoldAddresses = its.Addresses
		open, err := queryHolds(ctx, tx, `WHERE h.sandbox_id = $1::uuid AND h.kind = 'address' AND h.state = 'approved' AND h.until > NOW()`, item.ID)
		if err != nil {
			return err
		}
		item.EgressAllow = slices.Clone(item.EgressAllow)
		for _, hold := range open {
			for _, rule := range its.Addresses {
				if !coversName(rule, hold.What) {
					continue
				}
				if _, port, ok := strings.Cut(rule, ":"); ok {
					item.EgressAllow = append(item.EgressAllow, hold.What+":"+port)
				} else {
					item.EgressAllow = append(item.EgressAllow, hold.What)
				}
			}
		}
	}
	return nil
}

// SandboxWithHolds is a sandbox with what its node has to open now.
func SandboxWithHolds(ctx context.Context, pool *pgxpool.Pool, item Sandbox) (Sandbox, error) {
	items := []Sandbox{item}
	err := withTenantTx(ctx, pool, item.OrganizationID, func(tx pgx.Tx) error { return withHolds(ctx, tx, items) })
	return items[0], err
}

// nodeCredentials are the keys of a sandbox for its node, with the ones that wait for a person. An agent from before
// this does not know how to wait, so it does not get those.
func nodeCredentials(ctx context.Context, tx pgx.Tx, item Sandbox, credentials []SandboxCredential) ([]NodeCredential, error) {
	out := ForNode(credentials)
	if len(out) == 0 {
		return out, nil
	}
	rules, err := holdRules(ctx, tx, item.ProjectID)
	if err != nil || len(rules.Credentials) == 0 {
		return out, err
	}
	var waits bool
	if err := tx.QueryRow(ctx, `SELECT sandbox_holds FROM nodes WHERE id = $1::uuid`, item.NodeID).Scan(&waits); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Hold = rules.rule(HoldCredential, CredentialName(out[i].Host)) != ""
	}
	return slices.DeleteFunc(out, func(it NodeCredential) bool { return it.Hold && !waits }), nil
}

// NodeCredentials is the same, with the values that item has.
func NodeCredentials(ctx context.Context, pool *pgxpool.Pool, item Sandbox) (out []NodeCredential, err error) {
	err = withTenantTx(ctx, pool, item.OrganizationID, func(tx pgx.Tx) error {
		out, err = nodeCredentials(ctx, tx, item, item.Credentials)
		return err
	})
	return out, err
}

// NodesWithSandboxes are the ones of this organization.
func NodesWithSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string) (ids []string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT node_id::text FROM sandboxes WHERE node_id IS NOT NULL AND state NOT IN ('expired', 'deleted')`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return ids, err
}

// SandboxHoldsCommand says if a rule is for this command.
func SandboxHoldsCommand(ctx context.Context, pool *pgxpool.Pool, item Sandbox, command string) (holds bool, err error) {
	err = withTenantTx(ctx, pool, item.OrganizationID, func(tx pgx.Tx) error {
		rules, err := holdRules(ctx, tx, item.ProjectID)
		holds = rules.rule(HoldCommand, command) != ""
		return err
	})
	return holds, err
}
