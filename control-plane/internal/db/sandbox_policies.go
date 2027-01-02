package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxPolicy is what the sandboxes can be (#447). An owner writes it, and it is for everybody. It is looked at when
// something is asked: what is running stays as it is.
type SandboxPolicy struct {
	ProjectID   string // Empty: for all the projects.
	Isolation   string
	Templates   []string
	EgressMode  string
	EgressAllow []string
	Approvals   bool
	Holds       *HoldRules // In a change, nil keeps the ones that there are.
	Record      *bool      // The same. Every new sandbox is recorded.
}

// SandboxAsk is what somebody wants.
type SandboxAsk struct {
	ProjectID   string
	Template    string
	Isolation   string
	EgressMode  string
	EgressAllow []string // Also the hosts of its credentials.
	DoNotAsk    bool     // Only say that it is not permitted.
}

type SandboxApproval struct {
	ID         string
	ProjectID  string
	Email      string
	Wants      string
	State      string
	AnsweredBy string
	CreatedAt  time.Time
	Until      time.Time
}

// An owner who says yes says it for this time.
const approvalTime = 24 * time.Hour

// sandboxPresets are the addresses that people open together, with a name.
var sandboxPresets = map[string][]string{
	"@python": {"pypi.org:443", "files.pythonhosted.org:443"},
	"@node":   {"registry.npmjs.org:443"},
	"@go":     {"proxy.golang.org:443", "sum.golang.org:443", "storage.googleapis.com:443"},
	"@rust":   {"index.crates.io:443", "static.crates.io:443"},
	"@alpine": {"dl-cdn.alpinelinux.org:443", "dl-cdn.alpinelinux.org:80"},
	"@debian": {"deb.debian.org:80", "deb.debian.org:443", "security.debian.org:80", "security.debian.org:443"},
	"@ubuntu": {"archive.ubuntu.com:80", "security.ubuntu.com:80", "ports.ubuntu.com:80"},
	"@github": {"github.com:443", "api.github.com:443", "codeload.github.com:443", "raw.githubusercontent.com:443", "objects.githubusercontent.com:443", "release-assets.githubusercontent.com:443"},
}

func openPresets(allow []string) ([]string, error) {
	var out []string
	for _, text := range allow {
		name := strings.ToLower(strings.TrimSpace(text))
		if !strings.HasPrefix(name, "@") {
			out = append(out, text)
			continue
		}
		addresses, ok := sandboxPresets[name]
		if !ok {
			names := []string{}
			for known := range sandboxPresets {
				names = append(names, known)
			}
			slices.Sort(names)
			return nil, fmt.Errorf("%w: there is no list %s. There are %s", ErrInvalidSandbox, text, strings.Join(names, ", "))
		}
		out = append(out, addresses...)
	}
	return out, nil
}

// SandboxOpensLess says if a sandbox reaches nothing new with a change.
func SandboxOpensLess(before, after Sandbox) bool {
	if after.EgressMode == "deny" || before.EgressMode == "open" {
		return true
	}
	return before.EgressMode == "restricted" && after.EgressMode == "restricted" && !slices.ContainsFunc(after.EgressAllow, func(asked string) bool {
		return !slices.ContainsFunc(before.EgressAllow, func(one string) bool { return covers(one, asked) })
	})
}

// covers says if this address of a policy also opens the one that somebody asks for.
func covers(policy, asked string) bool {
	host, port, _ := strings.Cut(policy, ":")
	wants, wantsPort, _ := strings.Cut(asked, ":")
	if port != "" && port != wantsPort {
		return false
	}
	if inside, ok := parseIPv4(host); ok {
		range_, ok := parseIPv4(wants)
		return ok && inside.Bits() <= range_.Bits() && inside.Contains(range_.Addr())
	}
	if _, err := netip.ParsePrefix(wants); err == nil {
		return false
	}
	if below, ok := strings.CutPrefix(host, "*."); ok {
		return strings.HasSuffix(strings.TrimPrefix(wants, "*."), "."+below) || wants == host
	}
	return host == wants
}

func (p SandboxPolicy) allowsTemplate(name string) bool {
	base, _, _ := strings.Cut(name, "@")
	return len(p.Templates) == 0 || slices.ContainsFunc(p.Templates, func(one string) bool {
		start, open := strings.CutSuffix(one, "*")
		return one == name || !strings.HasPrefix(name, SandboxImagePrefix) && one == base || open && strings.HasPrefix(name, start)
	})
}

// refuses says what this policy does not permit.
func (p SandboxPolicy) refuses(ask SandboxAsk) (why []string) {
	strong := map[string]int{SandboxRequireGVisor: 1, SandboxRequireMicroVM: 2}
	if strong[ask.Isolation] < strong[p.Isolation] {
		why = append(why, fmt.Sprintf("the isolation has to be %s", p.Isolation))
	}
	if !p.allowsTemplate(ask.Template) {
		why = append(why, fmt.Sprintf("%s is not one of the templates: %s", ask.Template, strings.Join(p.Templates, ", ")))
	}
	open := map[string]int{"deny": 0, "restricted": 1, "open": 2}
	// Restricted to nothing is how a sandbox without internet is asked for, also when nobody says a mode.
	nothing := ask.EgressMode == "restricted" && len(ask.EgressAllow) == 0
	if open[ask.EgressMode] > open[p.EgressMode] && !nothing {
		why = append(why, fmt.Sprintf("the internet can be %s at most", p.EgressMode))
	}
	if p.EgressMode == "restricted" && len(p.EgressAllow) > 0 || p.EgressMode == "deny" {
		for _, address := range ask.EgressAllow {
			if !slices.ContainsFunc(p.EgressAllow, func(one string) bool { return covers(one, address) }) {
				why = append(why, address+" is not one of the addresses")
			}
		}
	}
	if p.EgressMode == "restricted" && len(p.EgressAllow) == 0 {
		for _, address := range ask.EgressAllow {
			host, _, _ := strings.Cut(address, ":")
			if prefix, ok := parseIPv4(host); ok && prefix.Bits() < 8 {
				why = append(why, address+" is most of the internet, and it can be restricted at most")
			}
		}
	}
	return why
}

func sandboxPolicies(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxPolicy, error) {
	rows, err := tx.Query(ctx, `SELECT COALESCE(project_id::text, ''), isolation, templates, egress_mode, egress_allow, approvals, hold_addresses, hold_credentials, hold_commands, record FROM sandbox_policies `+rest+` ORDER BY project_id NULLS FIRST`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p SandboxPolicy, err error) {
		p.Holds = &HoldRules{}
		return p, row.Scan(&p.ProjectID, &p.Isolation, &p.Templates, &p.EgressMode, &p.EgressAllow, &p.Approvals, &p.Holds.Addresses, &p.Holds.Credentials, &p.Holds.Commands, &p.Record)
	})
}

func ListSandboxPolicies(ctx context.Context, pool *pgxpool.Pool, tenantID string) (found []SandboxPolicy, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = sandboxPolicies(ctx, tx, "")
		return err
	})
	return found, err
}

// misses says if some rule of these is not in the others.
func (r *HoldRules) misses(others HoldRules) bool {
	if r == nil {
		return false
	}
	for _, it := range [][2][]string{{r.Addresses, others.Addresses}, {r.Credentials, others.Credentials}, {r.Commands, others.Commands}} {
		if slices.ContainsFunc(it[0], func(rule string) bool { return !slices.Contains(it[1], rule) }) {
			return true
		}
	}
	return false
}

// SetSandboxPolicy saves the one of a project, or of the organization. One that permits everything is deleted. With an access token, what waits for a person can only be more: or a
// program could take away the question that stops it.
func SetSandboxPolicy(ctx context.Context, pool *pgxpool.Pool, tenantID string, p SandboxPolicy, token bool, actor AuditActor) (saved SandboxPolicy, err error) {
	p.EgressMode = firstNonEmpty(p.EgressMode, "open")
	if !slices.Contains([]string{"", SandboxRequireGVisor, SandboxRequireMicroVM}, p.Isolation) || !slices.Contains([]string{"open", "restricted", "deny"}, p.EgressMode) {
		return p, fmt.Errorf("%w: the isolation is require-gvisor, require-microvm or empty, and the internet open, restricted or deny", ErrInvalidSandbox)
	}
	if len(p.Templates) > 100 {
		return p, fmt.Errorf("%w: at most 100 templates", ErrInvalidSandbox)
	}
	if p.EgressAllow, _, err = NormalizeSandboxEgress(p.EgressAllow); err != nil {
		return p, err
	}
	if len(p.EgressAllow) > 0 && p.EgressMode != "restricted" {
		return p, fmt.Errorf("%w: a list of addresses needs the internet restricted", ErrInvalidSandbox)
	}
	for i, name := range p.Templates {
		if p.Templates[i] = strings.TrimSpace(name); p.Templates[i] == "" {
			return p, fmt.Errorf("%w: a template without a name", ErrInvalidSandbox)
		}
	}
	if p.Holds != nil {
		holds, err := normalizeHolds(*p.Holds)
		if err != nil {
			return p, err
		}
		p.Holds = &holds
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		old, err := sandboxPolicies(ctx, tx, `WHERE project_id IS NOT DISTINCT FROM NULLIF($1, '')::uuid`, p.ProjectID)
		if err != nil {
			return err
		}
		if len(old) == 0 {
			old = []SandboxPolicy{{Holds: &HoldRules{}, Record: new(bool)}}
		}
		if p.Holds == nil {
			p.Holds = old[0].Holds
		}
		if p.Record == nil {
			p.Record = old[0].Record
		}
		if token && old[0].Holds.misses(*p.Holds) {
			return SandboxProblemf(SandboxPolicyRefuses, "an access token cannot take away what waits for a person: an owner does it in the panel")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sandbox_policies WHERE project_id IS NOT DISTINCT FROM NULLIF($1, '')::uuid`, p.ProjectID); err != nil {
			return err
		}
		if p.Isolation != "" || len(p.Templates) > 0 || p.EgressMode != "open" || !p.Holds.empty() || *p.Record {
			if _, err := tx.Exec(ctx, `INSERT INTO sandbox_policies (organization_id, project_id, isolation, templates, egress_mode, egress_allow, approvals, hold_addresses, hold_credentials, hold_commands, record) VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
				tenantID, p.ProjectID, p.Isolation, nonNil(p.Templates), p.EgressMode, nonNil(p.EgressAllow), p.Approvals, nonNil(p.Holds.Addresses), nonNil(p.Holds.Credentials), nonNil(p.Holds.Commands), *p.Record); err != nil {
				return err
			}
		}
		text, _ := json.Marshal(p)
		return writeAudit(ctx, tx, tenantID, "sandbox.policy", "organization", firstNonEmpty(p.ProjectID, tenantID), actor, map[string]string{"policy": string(text)})
	})
	return p, err
}

// LeastSandboxIsolation is what one without an isolation of its own gets: what the policies ask for, or nothing.
func LeastSandboxIsolation(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (least string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err := sandboxPolicies(ctx, tx, `WHERE project_id IS NULL OR project_id::text = $1`, projectID)
		for _, p := range all {
			if p.Isolation == SandboxRequireMicroVM || least == "" {
				least = p.Isolation
			}
		}
		return err
	})
	return least, err
}

// SandboxIsRecorded says if the policies record every new sandbox of a project.
func SandboxIsRecorded(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (yes bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_policies WHERE record AND (project_id IS NULL OR project_id::text = $1))`, projectID).Scan(&yes)
	})
	return yes, err
}

// CheckSandboxPolicy fails when a policy does not permit it, unless an owner accepted this same thing for this
// person. The first time, it saves the question for the owners.
func CheckSandboxPolicy(ctx context.Context, pool *pgxpool.Pool, tenantID string, ask SandboxAsk, actor AuditActor) error {
	var refused error
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err := sandboxPolicies(ctx, tx, `WHERE project_id IS NULL OR project_id::text = $1`, ask.ProjectID)
		if err != nil {
			return err
		}
		var why []string
		canAsk := true
		for _, p := range all {
			if no := p.refuses(ask); len(no) > 0 {
				why, canAsk = append(why, no...), canAsk && p.Approvals
			}
		}
		if len(why) == 0 {
			return nil
		}
		slices.Sort(why)
		reason := strings.Join(slices.Compact(why), "; ")
		refused = SandboxProblemf(SandboxPolicyRefuses, "the rules of the organization do not permit it: %s", reason)
		if !canAsk || actor.UserID == "" {
			return nil
		}
		allow := slices.Clone(ask.EgressAllow)
		slices.Sort(allow)
		text, _ := json.Marshal([]any{actor.UserID, ask.ProjectID, ask.Template, ask.Isolation, ask.EgressMode, allow})
		sum := sha256.Sum256(text)
		mark := hex.EncodeToString(sum[:])
		// All of it: what an owner accepts is all of it too.
		wants := strings.TrimSpace(fmt.Sprintf("%s, %s, internet %s %s", ask.Template, ask.Isolation, ask.EgressMode, strings.Join(allow, " ")))
		var id, state string
		var good bool
		err = tx.QueryRow(ctx, `SELECT id::text, state, until > NOW() FROM sandbox_approvals WHERE mark = $1`, mark).Scan(&id, &state, &good)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		switch {
		case good && state == "approved":
			refused = nil
			return nil
		case good && state == "refused":
			refused = SandboxProblemf(SandboxPolicyRefuses, "the rules of the organization do not permit it, and an owner said no: %s", reason)
			return nil
		case !good && ask.DoNotAsk:
			refused = SandboxProblemf(SandboxPolicyRefuses, "the rules of the organization do not permit it: %s. An owner can accept it, and nobody asked yet", reason)
			return nil
		case !good:
			if err := tx.QueryRow(ctx, `INSERT INTO sandbox_approvals (organization_id, project_id, user_id, email, wants, mark) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)
				ON CONFLICT (organization_id, mark) DO UPDATE SET state = 'pending', answered_by = '', created_at = NOW(), until = NOW() + INTERVAL '7 days' RETURNING id::text`,
				tenantID, ask.ProjectID, actor.UserID, actor.Email, wants, mark).Scan(&id); err != nil {
				return err
			}
			if err := writeAudit(ctx, tx, tenantID, "sandbox.approval_asked", "sandbox_approval", id, actor, map[string]string{"wants": wants}); err != nil {
				return err
			}
		}
		refused = SandboxProblemf(SandboxPolicyRefuses, "the rules of the organization do not permit it: %s. An owner can accept it (request %s): then ask again", reason, id)
		return nil
	})
	if err != nil {
		return err
	}
	return refused
}

func ListSandboxApprovals(ctx context.Context, pool *pgxpool.Pool, tenantID string) (found []SandboxApproval, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, project_id::text, email, wants, state, answered_by, created_at, until FROM sandbox_approvals WHERE until > NOW() ORDER BY state = 'pending' DESC, created_at DESC LIMIT 200`)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SandboxApproval])
		return err
	})
	return found, err
}

// AnswerSandboxApproval is the answer of an owner. A yes is good for a day.
func AnswerSandboxApproval(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, yes bool, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		state := map[bool]string{true: "approved", false: "refused"}[yes]
		var wants, email string
		err := tx.QueryRow(ctx, `UPDATE sandbox_approvals SET state = $2, answered_by = $3, until = NOW() + make_interval(secs => $4) WHERE id::text = $1 AND until > NOW() RETURNING wants, email`,
			id, state, actor.Email, approvalTime.Seconds()).Scan(&wants, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return SandboxProblemf(SandboxNotFound, "this request does not exist, or it is old")
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.approval_"+state, "sandbox_approval", id, actor, map[string]string{"wants": wants, "person": email})
	})
}
