package db

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ModelAsk is a request of a sandbox to its model, before it goes to the provider.
type ModelAsk struct {
	SandboxID, Method, Path, Model string
	RequestBytes, MaxOutput        int64
}

// ModelAnswer says where the node has to ask, and with which key. With another status than 200, it asks nowhere.
type ModelAnswer struct {
	Status        int32
	Message, Code string
	Retry         time.Duration // 0: to ask again makes no sense.
	CallID        string        // Empty: it costs nothing.
	URL           string
	Header, Value string
}

// What a request that does not say its limit can use, and the most that one counts before its answer.
const (
	usualMaxOutput  = 32_000
	mostModelOutput = 128_000
	mostModelInput  = 200_000
)

// modelRoute is which path of the provider a request goes to. Only the ones whose use the answer says, and the ones that
// are free: with the key, the rest of the API could spend without a limit, or read what is of others.
func modelRoute(provider, method, path string) (rest string, free, ok bool) {
	rest, found := strings.CutPrefix(path, "/v1/")
	if !found || strings.ContainsAny(rest, `%\`) || strings.Contains(rest, "..") || strings.Contains(rest, "//") {
		return "", false, false
	}
	paid := []string{"chat/completions", "completions", "responses", "embeddings"}
	unpaid := []string{}
	if provider == ModelAnthropic {
		paid, unpaid = []string{"messages"}, []string{"messages/count_tokens"}
	}
	if method == http.MethodGet && (rest == "models" || strings.HasPrefix(rest, "models/")) || method == http.MethodPost && slices.Contains(unpaid, rest) {
		return rest, true, true
	}
	return rest, false, method == http.MethodPost && slices.Contains(paid, rest)
}

func refuseModel(status int32, code, format string, args ...any) ModelAnswer {
	return ModelAnswer{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// StartModelCall decides if a request goes on, and keeps its place in the budgets until EndModelCall. One at a time for
// each model: two at once cannot both take what is left.
func StartModelCall(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, ask ModelAsk) (answer ModelAnswer, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err := querySandboxes(ctx, tx, `WHERE s.id::text = $1 AND s.node_id = $2::uuid AND s.state = 'running' AND s.expires_at > NOW()`, ask.SandboxID, nodeID)
		if err != nil {
			return err
		}
		if len(found) == 0 || found[0].ModelID == "" {
			answer = refuseModel(http.StatusForbidden, "no_model", "this sandbox has no model")
			return nil
		}
		item := found[0]
		m, err := oneModel(ctx, tx, item.ModelID, "FOR UPDATE")
		if errors.Is(err, ErrSandboxModelNotFound) {
			answer = refuseModel(http.StatusForbidden, "model_disconnected", "somebody disconnected the model of this sandbox from Norix")
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sandboxes SET last_active_at = NOW() WHERE id = $1::uuid`, item.ID); err != nil {
			return err
		}
		rest, free, ok := modelRoute(m.Provider, ask.Method, ask.Path)
		if !ok {
			answer = refuseModel(http.StatusNotFound, "not_available", "Norix does not pass %s %q to this model: only the requests whose use it can count", modelWord(ask.Method), truncateText(modelWord(ask.Path), 80))
			return nil
		}
		call := modelCall{ModelID: m.ID, SandboxID: item.ID, SandboxName: item.Name, ProjectID: item.ProjectID, Model: modelWord(ask.Model)}
		if !free {
			if answer, err = admitModelCall(ctx, tx, m, &call, ask); err != nil || answer.Status != http.StatusOK {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO sandbox_model_calls (organization_id, model_id, node_id, sandbox_id, sandbox_name, project_id, model, tokens, usd)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6::uuid, $7, $8, $9) RETURNING id::text`,
				tenantID, call.ModelID, nodeID, call.SandboxID, call.SandboxName, call.ProjectID, call.Model, call.Tokens, call.USD).Scan(&answer.CallID); err != nil {
				return err
			}
		}
		key, err := openVariableValue(m.ciphertext, m.nonce)
		if err != nil {
			return fmt.Errorf("the key of the model %s was saved with another key of the panel: %w", m.Name, err)
		}
		answer.Status, answer.URL = http.StatusOK, m.Address+"/"+rest
		answer.Header, answer.Value = ModelHeader(m.Provider, key)
		return nil
	})
	if err != nil {
		return ModelAnswer{}, err
	}
	return answer, nil
}

// admitModelCall looks at the limits, and writes in call what it can use at most.
func admitModelCall(ctx context.Context, tx pgx.Tx, m SandboxModel, call *modelCall, ask ModelAsk) (ModelAnswer, error) {
	if call.Model == "" {
		return refuseModel(http.StatusBadRequest, "invalid_request", "the request does not say which model it wants"), nil
	}
	input := min(max(ask.RequestBytes, 0)/4, mostModelInput)
	output := min(ask.MaxOutput, mostModelOutput)
	if output <= 0 {
		output = usualMaxOutput
	}
	price, priced := priceOf(m.Prices, call.Model)
	call.Tokens, call.USD = input+output, price.cost(input, 0, output)
	budgets, err := modelBudgets(ctx, tx, m.ID, call.SandboxID, call.ProjectID)
	if err != nil {
		return ModelAnswer{}, err
	}
	if !priced && slices.ContainsFunc(budgets, func(b ModelBudget) bool { return b.Unit == "usd" }) {
		return refuseModel(http.StatusForbidden, "model_without_price", "the model %s has no price in Norix, and its budget is in dollars: an administrator has to write it", call.Model), nil
	}
	if b := usedUpBudget(budgets); b != nil {
		answer := refuseModel(http.StatusTooManyRequests, "insufficient_quota", "%s", b.Say())
		return answer, nil
	}
	for _, b := range budgets {
		if b.Used+b.Promised >= b.Limit {
			answer := refuseModel(http.StatusTooManyRequests, "rate_limit_exceeded", "the requests that are being answered now can use what is left of the budget (%s): wait for them", b.What())
			answer.Retry = 5 * time.Second
			return answer, nil
		}
	}
	if m.PerMinute > 0 {
		var count int32
		var left float64
		if err := tx.QueryRow(ctx, `
			UPDATE sandbox_models SET minute_requests = CASE WHEN minute_at > NOW() - INTERVAL '1 minute' THEN minute_requests + 1 ELSE 1 END,
				minute_at = CASE WHEN minute_at > NOW() - INTERVAL '1 minute' THEN minute_at ELSE NOW() END
			WHERE id = $1::uuid RETURNING minute_requests, EXTRACT(EPOCH FROM minute_at + INTERVAL '1 minute' - NOW())::float8`, m.ID).Scan(&count, &left); err != nil {
			return ModelAnswer{}, err
		}
		if count > m.PerMinute {
			answer := refuseModel(http.StatusTooManyRequests, "rate_limit_exceeded", "this model takes %d requests in a minute, for all the sandboxes together", m.PerMinute)
			answer.Retry = time.Duration(math.Ceil(max(left, 1))) * time.Second
			return answer, nil
		}
	}
	return ModelAnswer{Status: http.StatusOK}, nil
}

func priceOf(prices []ModelPrice, model string) (ModelPrice, bool) {
	at := slices.IndexFunc(prices, func(p ModelPrice) bool { return p.Model == model })
	if at < 0 {
		return ModelPrice{}, false
	}
	return prices[at], true
}

func (p ModelPrice) cost(input, cached, output int64) float64 {
	return (float64(input)*p.Input + float64(cached)*p.Cached + float64(output)*p.Output) / 1e6
}

// What is the budget in words.
func (b ModelBudget) What() string {
	limit := "$" + strconv.FormatFloat(b.Limit, 'f', -1, 64)
	if b.Unit == "tokens" {
		limit = withCommas(int64(b.Limit)) + " tokens"
	}
	whose := map[string]string{BudgetOfTeam: "for all the sandboxes of the team", BudgetOfProject: "for this project", BudgetOfSandbox: "for each sandbox"}[b.Scope]
	return fmt.Sprintf("%s a %s, %s", limit, b.Period, whose)
}

// Say is for the one who cannot go on.
func (b ModelBudget) Say() string {
	return fmt.Sprintf("the budget of this model is used up: %s. It starts again at %s UTC. An administrator can give it more in Norix, in Sandboxes > Models", b.What(), b.ResetsAt.UTC().Format("2006-01-02 15:04"))
}

func withCommas(number int64) string {
	text := strconv.FormatInt(number, 10)
	for at := len(text) - 3; at > 0; at -= 3 {
		text = text[:at] + "," + text[at:]
	}
	return text
}

// ModelEnd is how a request ended. Without Known, the tokens are what the node could see, and not what was used.
type ModelEnd struct {
	CallID                string
	Status                int32
	Known                 bool
	Input, Cached, Output int64
}

// EndModelCall counts a request. Twice the same one counts once.
func EndModelCall(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, end ModelEnd) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `DELETE FROM sandbox_model_calls WHERE id::text = $1 AND node_id = $2::uuid RETURNING `+modelCallColumns, end.CallID, nodeID)
		if err != nil {
			return err
		}
		call, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[modelCall])
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if state, message := stateOfAnswer(end.Status); state != "" {
			if _, err := tx.Exec(ctx, `UPDATE sandbox_models SET state = $2, message = $3 WHERE id = $1::uuid AND state <> $2`, call.ModelID, state, message); err != nil {
				return err
			}
		}
		// With an error there is no answer to pay. 0 is another thing: it could have answered, and nobody knows.
		if end.Status >= 300 && !end.Known {
			return nil
		}
		// A node that somebody controls cannot pass these.
		const most = 100_000_000
		input, cached, output := min(max(end.Input, 0), most), min(max(end.Cached, 0), most), min(max(end.Output, 0), most)
		var prices []ModelPrice
		if err := tx.QueryRow(ctx, `SELECT prices FROM sandbox_models WHERE id = $1::uuid`, call.ModelID).Scan(&prices); err != nil {
			return err
		}
		price, _ := priceOf(prices, call.Model)
		if end.Known {
			return addModelUsage(ctx, tx, tenantID, call, ModelTokens{Requests: 1, Input: input, Cached: cached, Output: output}, price.cost(input, cached, output))
		}
		tokens, usd := call.Tokens, call.USD
		if output > 0 { // Part of the answer came.
			tokens, usd = input+cached+output, price.cost(input, cached, output)
		}
		return addModelUsage(ctx, tx, tenantID, call, ModelTokens{UnknownRequests: 1, UnknownTokens: tokens}, usd)
	})
}

// stateOfAnswer is what the answer of a provider says of its key. Empty: nothing.
func stateOfAnswer(status int32) (state, message string) {
	switch {
	case status == http.StatusUnauthorized:
		return ModelKeyRefused, "the provider refused the key"
	case status >= 200 && status < 300:
		return ModelWorks, ""
	}
	return "", ""
}

// StateOfModelCheck is for the answer of the list of models.
func StateOfModelCheck(status int32) (state, message string) {
	if state, message = stateOfAnswer(status); state == "" {
		if status == http.StatusForbidden {
			return ModelKeyRefused, "the provider refused the key"
		}
		state, message = ModelChecking, fmt.Sprintf("the provider answered %d: the first request of a sandbox will say if the key is good", status)
	}
	return state, message
}
