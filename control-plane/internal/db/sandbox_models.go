package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxModel is a provider of models that the sandboxes use without its key (#486). The node asks StartModelCall
// before each request, and says in EndModelCall what the provider counted (agent/src/sandbox_models.rs).
type SandboxModel struct {
	ID, Name, Provider, Address string
	State, Message              string // As in the database; the API adds "low" and "used_up".
	PerMinute                   int32
	Prices                      []ModelPrice
	CreatedAt                   time.Time
	Budgets                     []ModelBudget
	Month                       ModelTokens
	Sandboxes                   int32

	ciphertext, nonce []byte
}

// ModelPrice is in dollars for each million tokens.
type ModelPrice struct {
	Model  string  `json:"model"`
	Input  float64 `json:"input"`
	Cached float64 `json:"cached"`
	Output float64 `json:"output"`
}

type ModelBudget struct {
	ID, Scope, ProjectID, Unit, Period string
	Limit, Used                        float64 // Used has no requests that are being answered.
	Promised                           float64 // What those can use at most.
	ResetsAt                           time.Time
}

type ModelTokens struct {
	Requests, Input, Cached, Output int64
	USD                             float64
	UnknownRequests, UnknownTokens  int64
}

const (
	ModelAnthropic  = "anthropic"
	ModelOpenAI     = "openai"
	ModelCompatible = "compatible"

	ModelChecking   = "checking"
	ModelWorks      = "works"
	ModelKeyRefused = "key_refused"

	BudgetOfTeam    = "organization"
	BudgetOfProject = "project"
	BudgetOfSandbox = "sandbox"

	defaultDailyTokens = 2_000_000
	mostModels         = 20
	mostBudgets        = 50
	mostPrices         = 100
	// Names of models of one provider in a day. A sandbox writes them, so the rest are together.
	mostModelNames = 100
	otherModels    = "others"
	// What nobody said that it ended in this time does not end.
	longestModelCall = time.Hour
)

var ErrSandboxModelNotFound = fmt.Errorf("%w: this model is not connected", ErrSandboxNotFound)

func modelProblem(format string, args ...any) error {
	return SandboxProblemf(SandboxInvalid, format, args...)
}

var modelAddresses = map[string]string{ModelAnthropic: "https://api.anthropic.com/v1", ModelOpenAI: "https://api.openai.com/v1"}

// NormalizeModelAddress checks the address of a provider. In a private network it has to be one IPv4 with its port, as
// in NormalizeSandboxEgress.
func NormalizeModelAddress(provider, address string) (string, error) {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if known, ok := modelAddresses[provider]; ok {
		if address != "" && address != known {
			return "", modelProblem("the address of %s does not change: for another one, use the provider compatible", provider)
		}
		return known, nil
	}
	if provider != ModelCompatible {
		return "", modelProblem("the provider must be anthropic, openai or compatible")
	}
	if address != "" && !strings.Contains(address, "://") {
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" && parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || len(address) > 300 {
		return "", modelProblem("the address of a compatible provider is like https://models.example.com/v1")
	}
	host, port := strings.ToLower(parsed.Hostname()), parsed.Port()
	if _, err := netip.ParseAddr(host); err == nil {
		check := host
		if port != "" {
			check += ":" + port
		}
		_, private, err := NormalizeSandboxEgress([]string{check})
		if err != nil {
			return "", err
		}
		if len(private) == 0 && parsed.Scheme != "https" {
			return "", modelProblem("the key would travel without encryption: use https:// outside of a private network")
		}
	} else if !sandboxDomain(host) || strings.HasPrefix(host, "*") {
		return "", modelProblem("%q is not the name of a server", host)
	} else if parsed.Scheme != "https" {
		return "", modelProblem("the key would travel without encryption: use https:// outside of a private network")
	}
	if parsed.Path == "" {
		address += "/v1"
	}
	return address, nil
}

func cleanModelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", modelProblem("the name of a model has between 1 and 60 characters")
	}
	return name, nil
}

func checkModelKey(provider, key string) error {
	if len(key) > 8192 || strings.ContainsFunc(key, func(c rune) bool { return c <= ' ' || c > '~' }) {
		return modelProblem("the key has to be one line, without spaces")
	}
	if key == "" && provider != ModelCompatible {
		return modelProblem("the key is missing")
	}
	return nil
}

// ModelHeader is where a provider expects its key.
func ModelHeader(provider, key string) (header, value string) {
	switch {
	case key == "":
		return "", ""
	case provider == ModelAnthropic:
		return "x-api-key", key
	}
	return "Authorization", "Bearer " + key
}

// ModelVariables are the ones that the usual programs and libraries read. The key in them is not one: they refuse to
// start without it, and the node puts the real one in its place.
func ModelVariables(provider string) map[string]string {
	const address, key = "http://model.norix:4180", "norix"
	switch provider {
	case ModelAnthropic:
		return map[string]string{"ANTHROPIC_BASE_URL": address, "ANTHROPIC_API_BASE": address, "ANTHROPIC_API_KEY": key}
	case ModelOpenAI, ModelCompatible:
		return map[string]string{"OPENAI_BASE_URL": address + "/v1", "OPENAI_API_BASE": address + "/v1", "OPENAI_API_KEY": key}
	}
	return nil
}

const modelColumns = `m.id::text, m.name, m.provider, m.address, m.state, m.message, m.requests_per_minute, m.prices, m.created_at, m.key_ciphertext, m.key_nonce`

func scanModel(row pgx.CollectableRow) (m SandboxModel, err error) {
	err = row.Scan(&m.ID, &m.Name, &m.Provider, &m.Address, &m.State, &m.Message, &m.PerMinute, &m.Prices, &m.CreatedAt, &m.ciphertext, &m.nonce)
	return m, err
}

func modelsWhere(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxModel, error) {
	rows, err := tx.Query(ctx, `SELECT `+modelColumns+` FROM sandbox_models m `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanModel)
}

func oneModel(ctx context.Context, tx pgx.Tx, id, rest string) (SandboxModel, error) {
	found, err := modelsWhere(ctx, tx, `WHERE m.id::text = $1 `+rest, id)
	if err == nil && len(found) == 0 {
		err = ErrSandboxModelNotFound
	}
	if err != nil {
		return SandboxModel{}, err
	}
	return found[0], nil
}

// modelBudgets has the budgets of a model, with what they used. For a sandbox, only the ones that count for it, and the
// ones of each sandbox are its own. Without it, they are the one of the sandbox that used the most.
func modelBudgets(ctx context.Context, tx pgx.Tx, modelID, sandboxID, projectID string) ([]ModelBudget, error) {
	spent := func(table, tokens, usd, when string) string {
		return `COALESCE((SELECT MAX(part) FROM (SELECT SUM(CASE b.unit WHEN 'usd' THEN ` + usd + ` ELSE ` + tokens + ` END) AS part
			FROM ` + table + ` u WHERE u.model_id = b.model_id ` + when + `
				AND (b.scope <> 'project' OR u.project_id = b.project_id) AND (b.scope <> 'sandbox' OR $2 = '' OR u.sandbox_id::text = $2)
			GROUP BY CASE WHEN b.scope = 'sandbox' THEN u.sandbox_id END) parts), 0)::float8`
	}
	rows, err := tx.Query(ctx, `
		SELECT b.id::text, b.scope, COALESCE(b.project_id::text, ''), b.unit, b.period, b.most,
			`+spent("sandbox_model_usage", "u.input + u.cached + u.output + u.unknown_tokens", "u.usd + u.unknown_usd", "AND u.day >= p.start::date")+`,
			`+spent("sandbox_model_calls", "u.tokens", "u.usd", "")+`,
			(p.start + ('1 ' || b.period)::interval) AT TIME ZONE 'UTC'
		FROM sandbox_model_budgets b, LATERAL (SELECT date_trunc(b.period, NOW() AT TIME ZONE 'UTC') AS start) p
		WHERE b.model_id = $1::uuid AND ($2 = '' OR b.scope <> 'project' OR b.project_id::text = $3)
		ORDER BY b.scope, b.period, b.unit, b.id`, modelID, sandboxID, projectID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (b ModelBudget, err error) {
		return b, row.Scan(&b.ID, &b.Scope, &b.ProjectID, &b.Unit, &b.Period, &b.Limit, &b.Used, &b.Promised, &b.ResetsAt)
	})
}

const modelTokenSums = `COALESCE(SUM(u.requests), 0)::bigint, COALESCE(SUM(u.input), 0)::bigint, COALESCE(SUM(u.cached), 0)::bigint, COALESCE(SUM(u.output), 0)::bigint,
	COALESCE(SUM(u.usd), 0)::float8, COALESCE(SUM(u.unknown_requests), 0)::bigint, COALESCE(SUM(u.unknown_tokens), 0)::bigint`

func (t *ModelTokens) fields() []any {
	return []any{&t.Requests, &t.Input, &t.Cached, &t.Output, &t.USD, &t.UnknownRequests, &t.UnknownTokens}
}

const thisMonth = `u.day >= date_trunc('month', NOW() AT TIME ZONE 'UTC')::date`

func fillModel(ctx context.Context, tx pgx.Tx, m *SandboxModel) (err error) {
	if m.Budgets, err = modelBudgets(ctx, tx, m.ID, "", ""); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT `+modelTokenSums+` FROM sandbox_model_usage u WHERE u.model_id = $1::uuid AND `+thisMonth, m.ID).Scan(m.Month.fields()...); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandboxes WHERE model_id = $1::uuid AND state NOT IN ('expired', 'deleted')`, m.ID).Scan(&m.Sandboxes)
}

func ListSandboxModels(ctx context.Context, pool *pgxpool.Pool, tenantID string) (all []SandboxModel, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if all, err = modelsWhere(ctx, tx, `ORDER BY m.created_at, m.id`); err != nil {
			return err
		}
		for i := range all {
			if err := fillModel(ctx, tx, &all[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return all, err
}

// SandboxModelKey is the model with its key, for the one who asks the provider.
func SandboxModelKey(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (m SandboxModel, key string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		m, err = oneModel(ctx, tx, id, "")
		return err
	})
	if err == nil {
		key, err = openVariableValue(m.ciphertext, m.nonce)
	}
	return m, key, err
}

func isTaken(err error) bool {
	var conflict *pgconn.PgError
	return errors.As(err, &conflict) && conflict.Code == "23505"
}

func modelNameTaken(err error, name string) error {
	if isTaken(err) {
		return modelProblem("there is already a model called %s", name)
	}
	return err
}

// ConnectSandboxModel saves it. The caller looks at its key after that, and SetSandboxModelState says how it went.
func ConnectSandboxModel(ctx context.Context, pool *pgxpool.Pool, tenantID string, in SandboxModel, key string, daily int64, noBudget bool, actor AuditActor) (m SandboxModel, err error) {
	if in.Address, err = NormalizeModelAddress(in.Provider, in.Address); err != nil {
		return m, err
	}
	if in.Name == "" {
		in.Name = map[string]string{ModelAnthropic: "Anthropic", ModelOpenAI: "OpenAI"}[in.Provider]
		if in.Name == "" {
			parsed, _ := url.Parse(in.Address)
			in.Name = truncateText(parsed.Hostname(), 60)
		}
	}
	if in.Name, err = cleanModelName(in.Name); err != nil {
		return m, err
	}
	if err := checkModelKey(in.Provider, key); err != nil {
		return m, err
	}
	if in.PerMinute < 0 || daily < 0 {
		return m, modelProblem("a limit cannot be less than 0")
	}
	if daily == 0 {
		daily = defaultDailyTokens
	}
	ciphertext, nonce, err := sealVariableValue(key)
	if err != nil {
		return m, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sandbox_models:' || $1, 0))`, tenantID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_models`).Scan(&count); err != nil {
			return err
		}
		if count >= mostModels {
			return modelProblem("%d models at most", mostModels)
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO sandbox_models (organization_id, name, provider, address, key_ciphertext, key_nonce, requests_per_minute)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7) RETURNING id::text`, tenantID, in.Name, in.Provider, in.Address, ciphertext, nonce, in.PerMinute).Scan(&id); err != nil {
			return modelNameTaken(err, in.Name)
		}
		budget := "none"
		if !noBudget {
			budget = fmt.Sprintf("%d tokens a day", daily)
			if _, err := tx.Exec(ctx, `INSERT INTO sandbox_model_budgets (organization_id, model_id, scope, unit, period, most) VALUES ($1::uuid, $2::uuid, 'organization', 'tokens', 'day', $3)`,
				tenantID, id, float64(daily)); err != nil {
				return err
			}
		}
		if err := writeAudit(ctx, tx, tenantID, "sandbox_model.connected", "sandbox_model", id, actor, map[string]string{"name": in.Name, "provider": in.Provider, "address": in.Address, "budget": budget}); err != nil {
			return err
		}
		if m, err = oneModel(ctx, tx, id, ""); err != nil {
			return err
		}
		return fillModel(ctx, tx, &m)
	})
	return m, err
}

// ModelChange has nil in what stays.
type ModelChange struct {
	Name, Address, Key *string
	PerMinute          *int32
}

// ChangeSandboxModel returns if somebody has to look at the key again.
func ChangeSandboxModel(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, change ModelChange, actor AuditActor) (m SandboxModel, again bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if m, err = oneModel(ctx, tx, id, "FOR UPDATE"); err != nil {
			return err
		}
		changed := []string{}
		if change.Name != nil && *change.Name != m.Name {
			if m.Name, err = cleanModelName(*change.Name); err != nil {
				return err
			}
			changed = append(changed, "name")
		}
		if change.PerMinute != nil && *change.PerMinute != m.PerMinute {
			if m.PerMinute = *change.PerMinute; m.PerMinute < 0 {
				return modelProblem("a limit cannot be less than 0")
			}
			changed = append(changed, "requests_per_minute")
		}
		if change.Address != nil {
			address, err := NormalizeModelAddress(m.Provider, *change.Address)
			if err != nil {
				return err
			}
			if address != m.Address {
				// Or whoever can change it would receive the key.
				if change.Key == nil {
					return modelProblem("another address needs the key again")
				}
				m.Address = address
				changed = append(changed, "address")
			}
		}
		if change.Key != nil {
			if err := checkModelKey(m.Provider, *change.Key); err != nil {
				return err
			}
			if m.ciphertext, m.nonce, err = sealVariableValue(*change.Key); err != nil {
				return err
			}
			m.State, m.Message, again = ModelChecking, "", true
			changed = append(changed, "key")
		}
		if len(changed) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE sandbox_models SET name = $2, address = $3, key_ciphertext = $4, key_nonce = $5, requests_per_minute = $6, state = $7, message = $8, updated_at = NOW() WHERE id = $1::uuid`,
				m.ID, m.Name, m.Address, m.ciphertext, m.nonce, m.PerMinute, m.State, m.Message); err != nil {
				return modelNameTaken(err, m.Name)
			}
			if err := writeAudit(ctx, tx, tenantID, "sandbox_model.changed", "sandbox_model", m.ID, actor, map[string]string{"name": m.Name, "changed": strings.Join(changed, ", ")}); err != nil {
				return err
			}
		}
		return fillModel(ctx, tx, &m)
	})
	return m, again, err
}

// SetSandboxModelState is how the last look at the key went, if nobody changed the key meanwhile.
func SetSandboxModelState(ctx context.Context, pool *pgxpool.Pool, tenantID string, m SandboxModel, state, message string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_models SET state = $3, message = $4 WHERE id = $1::uuid AND key_nonce = $2`, m.ID, m.nonce, state, truncateText(message, 300))
		return err
	})
}

func DisconnectSandboxModel(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		m, err := oneModel(ctx, tx, id, "FOR UPDATE")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sandbox_models WHERE id = $1::uuid`, m.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox_model.disconnected", "sandbox_model", m.ID, actor, map[string]string{"name": m.Name})
	})
}

func SetSandboxModelBudget(ctx context.Context, pool *pgxpool.Pool, tenantID, modelID string, b ModelBudget, actor AuditActor) (m SandboxModel, err error) {
	switch {
	case math.IsNaN(b.Limit) || b.Limit < 0 || b.Limit > 1e15:
		return m, modelProblem("the limit of a budget is a number that is not less than 0")
	case b.Limit == 0 && b.ID == "":
		return m, modelProblem("a budget needs a limit")
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if m, err = oneModel(ctx, tx, modelID, "FOR UPDATE"); err != nil {
			return err
		}
		if m.Budgets, err = modelBudgets(ctx, tx, m.ID, "", ""); err != nil {
			return err
		}
		if b.ID != "" {
			at := slices.IndexFunc(m.Budgets, func(it ModelBudget) bool { return it.ID == b.ID })
			if at < 0 {
				return modelProblem("this model does not have that budget")
			}
			// What does not come stays.
			old := m.Budgets[at]
			b.Scope, b.Unit, b.Period = firstNonEmpty(b.Scope, old.Scope), firstNonEmpty(b.Unit, old.Unit), firstNonEmpty(b.Period, old.Period)
			if b.Scope == BudgetOfProject {
				b.ProjectID = firstNonEmpty(b.ProjectID, old.ProjectID)
			}
		} else if len(m.Budgets) >= mostBudgets {
			return modelProblem("%d budgets at most", mostBudgets)
		}
		switch {
		case b.Scope != BudgetOfTeam && b.Scope != BudgetOfProject && b.Scope != BudgetOfSandbox:
			return modelProblem("the scope of a budget is organization, project or sandbox")
		case b.Unit != "tokens" && b.Unit != "usd":
			return modelProblem("the unit of a budget is tokens or usd")
		case b.Period != "day" && b.Period != "week" && b.Period != "month":
			return modelProblem("the period of a budget is day, week or month")
		case (b.Scope == BudgetOfProject) != (b.ProjectID != ""):
			return modelProblem("a project goes with the scope project, and only with it")
		case b.Unit == "usd" && len(m.Prices) == 0 && b.Limit > 0:
			return modelProblem("a budget in dollars needs the prices of the models first")
		}
		if b.ProjectID != "" {
			var there bool // the foreign key does not look at the organization
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id::text = $1)`, b.ProjectID).Scan(&there); err != nil {
				return err
			}
			if !there {
				return modelProblem("this project does not exist")
			}
		}
		more := map[string]string{"name": m.Name, "scope": b.Scope, "project_id": b.ProjectID, "limit": fmt.Sprintf("%v %s a %s", b.Limit, b.Unit, b.Period)}
		switch {
		case b.Limit == 0:
			more["limit"] = "none"
			_, err = tx.Exec(ctx, `DELETE FROM sandbox_model_budgets WHERE id = $1::uuid`, b.ID)
		case b.ID == "":
			_, err = tx.Exec(ctx, `INSERT INTO sandbox_model_budgets (organization_id, model_id, scope, project_id, unit, period, most) VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, '')::uuid, $5, $6, $7)`,
				tenantID, m.ID, b.Scope, b.ProjectID, b.Unit, b.Period, b.Limit)
		default:
			_, err = tx.Exec(ctx, `UPDATE sandbox_model_budgets SET scope = $2, project_id = NULLIF($3, '')::uuid, unit = $4, period = $5, most = $6 WHERE id = $1::uuid`,
				b.ID, b.Scope, b.ProjectID, b.Unit, b.Period, b.Limit)
		}
		if isTaken(err) {
			return modelProblem("there is already a budget like this one: change it")
		}
		if err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, tenantID, "sandbox_model.budget", "sandbox_model", m.ID, actor, more); err != nil {
			return err
		}
		return fillModel(ctx, tx, &m)
	})
	return m, err
}

func SetSandboxModelPrices(ctx context.Context, pool *pgxpool.Pool, tenantID, modelID string, prices []ModelPrice, actor AuditActor) (m SandboxModel, err error) {
	if len(prices) > mostPrices {
		return m, modelProblem("%d prices at most", mostPrices)
	}
	names := []string{}
	for i := range prices {
		p := &prices[i]
		p.Model = strings.TrimSpace(p.Model)
		if p.Model == "" || p.Model != modelWord(p.Model) {
			return m, modelProblem("%q is not the name of a model", p.Model)
		}
		if slices.Contains(names, p.Model) {
			return m, modelProblem("%s has two prices", p.Model)
		}
		for _, price := range []float64{p.Input, p.Cached, p.Output} {
			if math.IsNaN(price) || price < 0 || price > 1e6 {
				return m, modelProblem("a price is in dollars for each million tokens, and not less than 0")
			}
		}
		names = append(names, p.Model)
	}
	if prices == nil {
		prices = []ModelPrice{}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if m, err = oneModel(ctx, tx, modelID, "FOR UPDATE"); err != nil {
			return err
		}
		m.Prices = prices
		if _, err := tx.Exec(ctx, `UPDATE sandbox_models SET prices = $2, updated_at = NOW() WHERE id = $1::uuid`, m.ID, prices); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, tenantID, "sandbox_model.prices", "sandbox_model", m.ID, actor, map[string]string{"name": m.Name, "models": strings.Join(names, ", ")}); err != nil {
			return err
		}
		return fillModel(ctx, tx, &m)
	})
	return m, err
}

// modelWord is the name of a model that a program wrote, without what a name does not have.
func modelWord(name string) string {
	name = strings.Map(func(c rune) rune {
		if c <= ' ' || c > '~' {
			return -1
		}
		return c
	}, name)
	return truncateText(name, 120)
}

// ModelUsage is what one group used, between two days.
type ModelUsage struct {
	Day, SandboxID, SandboxName, ProjectID, Model string
	Tokens                                        ModelTokens
}

func ListSandboxModelUsage(ctx context.Context, pool *pgxpool.Pool, tenantID, modelID string, from, to time.Time, by string) (usage []ModelUsage, err error) {
	columns, group, order := ``, ``, `SUM(u.input + u.cached + u.output + u.unknown_tokens) DESC, `
	switch by {
	case "", "day":
		columns, group, order = `u.day::text, '', '', '', ''`, `u.day`, ``
	case "sandbox":
		columns, group = `'', u.sandbox_id::text, MAX(u.sandbox_name), u.project_id::text, ''`, `u.sandbox_id, u.project_id`
	case "project":
		columns, group = `'', '', '', u.project_id::text, ''`, `u.project_id`
	case "model":
		columns, group = `'', '', '', '', u.model`, `u.model`
	default:
		return nil, modelProblem("by must be day, sandbox, project or model")
	}
	if to.Before(from) || to.Sub(from) > 400*24*time.Hour {
		return nil, modelProblem("from must be before to, and at most 400 days")
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if modelID != "" {
			if _, err := oneModel(ctx, tx, modelID, ""); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+columns+`, `+modelTokenSums+` FROM sandbox_model_usage u
			WHERE u.day BETWEEN $1::date AND $2::date AND ($3 = '' OR u.model_id::text = $3)
			GROUP BY `+group+` ORDER BY `+order+group+` LIMIT 1000`, from.UTC().Format(time.DateOnly), to.UTC().Format(time.DateOnly), modelID)
		if err != nil {
			return err
		}
		usage, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (u ModelUsage, err error) {
			return u, row.Scan(append([]any{&u.Day, &u.SandboxID, &u.SandboxName, &u.ProjectID, &u.Model}, u.Tokens.fields()...)...)
		})
		return err
	})
	return usage, err
}

// SandboxModelTotals has all that each model used, by its id.
func SandboxModelTotals(ctx context.Context, pool *pgxpool.Pool, tenantID string) (totals map[string]ModelTokens, err error) {
	totals = map[string]ModelTokens{}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT u.model_id::text, `+modelTokenSums+` FROM sandbox_model_usage u GROUP BY u.model_id`)
		if err != nil {
			return err
		}
		var id string
		var t ModelTokens
		_, err = pgx.ForEachRow(rows, append([]any{&id}, t.fields()...), func() error {
			totals[id] = t
			return nil
		})
		return err
	})
	return totals, err
}

// SandboxModelMonth is what one sandbox used this month, and the budget that stops it, if there is one.
func SandboxModelMonth(ctx context.Context, pool *pgxpool.Pool, item Sandbox) (month ModelTokens, usedUp *ModelBudget, err error) {
	err = withTenantTx(ctx, pool, item.OrganizationID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT `+modelTokenSums+` FROM sandbox_model_usage u WHERE u.sandbox_id = $1::uuid AND u.model_id::text = $2 AND `+thisMonth, item.ID, item.ModelID).Scan(month.fields()...); err != nil {
			return err
		}
		budgets, err := modelBudgets(ctx, tx, item.ModelID, item.ID, item.ProjectID)
		usedUp = usedUpBudget(budgets)
		return err
	})
	return month, usedUp, err
}

// usedUpBudget is the one that comes back last: until then, nothing passes.
func usedUpBudget(budgets []ModelBudget) (found *ModelBudget) {
	for i, b := range budgets {
		if b.Used >= b.Limit && (found == nil || b.ResetsAt.After(found.ResetsAt)) {
			found = &budgets[i]
		}
	}
	return found
}

// ForgetLostModelCalls counts the requests whose end nobody said, as not known.
func ForgetLostModelCalls(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `DELETE FROM sandbox_model_calls WHERE started_at < NOW() - $1::interval RETURNING `+modelCallColumns, longestModelCall)
		if err != nil {
			return err
		}
		lost, err := pgx.CollectRows(rows, pgx.RowToStructByPos[modelCall])
		if err != nil {
			return err
		}
		for _, call := range lost {
			if err := addModelUsage(ctx, tx, tenantID, call, ModelTokens{UnknownRequests: 1, UnknownTokens: call.Tokens}, call.USD); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `DELETE FROM sandbox_model_usage WHERE day < NOW() - INTERVAL '400 days'`)
		return err
	})
}

type modelCall struct {
	ID, ModelID, SandboxID, SandboxName, ProjectID, Model string
	Tokens                                                int64
	USD                                                   float64
}

const modelCallColumns = `id::text, model_id::text, sandbox_id::text, sandbox_name, project_id::text, model, tokens, usd`

// addModelUsage writes one request. usd is its cost, or the estimate when it is not known.
func addModelUsage(ctx context.Context, tx pgx.Tx, tenantID string, call modelCall, t ModelTokens, usd float64) error {
	known, unknown := usd, 0.0
	if t.UnknownRequests > 0 {
		known, unknown = 0, usd
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO sandbox_model_usage AS u (organization_id, model_id, sandbox_id, sandbox_name, project_id, model, day, requests, input, cached, output, usd, unknown_requests, unknown_tokens, unknown_usd)
		SELECT $1::uuid, $2::uuid, $3::uuid, $4, $5::uuid,
			CASE WHEN (SELECT COUNT(DISTINCT model) FROM sandbox_model_usage WHERE model_id = $2::uuid AND day = today AND model <> $6) < $7 THEN $6 ELSE $8 END,
			today, $9, $10, $11, $12, $13, $14, $15, $16
		FROM (SELECT (NOW() AT TIME ZONE 'UTC')::date AS today) t
		ON CONFLICT (model_id, day, sandbox_id, model) DO UPDATE SET sandbox_name = EXCLUDED.sandbox_name, requests = u.requests + EXCLUDED.requests,
			input = u.input + EXCLUDED.input, cached = u.cached + EXCLUDED.cached, output = u.output + EXCLUDED.output, usd = u.usd + EXCLUDED.usd,
			unknown_requests = u.unknown_requests + EXCLUDED.unknown_requests, unknown_tokens = u.unknown_tokens + EXCLUDED.unknown_tokens, unknown_usd = u.unknown_usd + EXCLUDED.unknown_usd`,
		tenantID, call.ModelID, call.SandboxID, call.SandboxName, call.ProjectID, call.Model, mostModelNames, otherModels,
		t.Requests, t.Input, t.Cached, t.Output, known, t.UnknownRequests, t.UnknownTokens, unknown)
	return err
}
