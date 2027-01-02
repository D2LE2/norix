package api

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// lowModel is the part of a budget from which Norix says that little is left.
const lowModel = 0.8

func modelTokensToProto(t db.ModelTokens) *paasv1.SandboxModelTokens {
	return &paasv1.SandboxModelTokens{Requests: t.Requests, Input: t.Input, Cached: t.Cached, Output: t.Output, Usd: t.USD, UnknownRequests: t.UnknownRequests, UnknownTokens: t.UnknownTokens}
}

func modelBudgetToProto(b db.ModelBudget) *paasv1.SandboxModelBudget {
	return &paasv1.SandboxModelBudget{Id: b.ID, Scope: b.Scope, ProjectId: b.ProjectID, Unit: b.Unit, Period: b.Period, Limit: b.Limit, Used: b.Used, ResetsAt: b.ResetsAt.Unix()}
}

func modelToProto(m db.SandboxModel) *paasv1.SandboxModel {
	out := &paasv1.SandboxModel{
		Id: m.ID, Name: m.Name, Provider: m.Provider, Address: m.Address, State: m.State, Message: m.Message, RequestsPerMinute: m.PerMinute,
		Month: modelTokensToProto(m.Month), Sandboxes: m.Sandboxes, CreatedAt: m.CreatedAt.Unix(),
	}
	for _, p := range m.Prices {
		out.Prices = append(out.Prices, &paasv1.SandboxModelPrice{Model: p.Model, Input: p.Input, Cached: p.Cached, Output: p.Output})
	}
	most, usedUp := 0.0, false
	for _, b := range m.Budgets {
		out.Budgets = append(out.Budgets, modelBudgetToProto(b))
		if part := b.Used / b.Limit; out.NearestBudgetId == "" || part > most {
			most, out.NearestBudgetId = part, b.ID
		}
		usedUp = usedUp || b.Scope == db.BudgetOfTeam && b.Used >= b.Limit
	}
	switch {
	case m.State == db.ModelKeyRefused:
	case usedUp:
		out.State = "used_up"
	case most >= lowModel:
		out.State = "low"
	}
	return out
}

func modelUseToProto(item db.Sandbox) *paasv1.SandboxModelUse {
	if item.ModelID == "" {
		return nil
	}
	return &paasv1.SandboxModelUse{Id: item.ModelID, Name: item.ModelName, Provider: item.ModelProvider}
}

func (service SandboxService) withModelMonth(ctx context.Context, item db.Sandbox, out *paasv1.SandboxModelUse) error {
	if out == nil {
		return nil
	}
	month, usedUp, err := db.SandboxModelMonth(ctx, service.pool, item)
	if err != nil {
		return internalError("what a sandbox used of its model", err)
	}
	out.Month = modelTokensToProto(month)
	if usedUp != nil {
		out.UsedUp = modelBudgetToProto(*usedUp)
	}
	return nil
}

// modelForSandbox is the one that somebody asked for, or none.
func (service SandboxService) modelForSandbox(ctx context.Context, org, id string) (m db.SandboxModel, err error) {
	if id != "" {
		m, _, err = db.SandboxModelKey(ctx, service.pool, org, id)
	}
	return m, err
}

func (service SandboxService) ListSandboxModels(ctx context.Context, _ *paasv1.ListSandboxModelsRequest) (*paasv1.ListSandboxModelsResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	all, err := db.ListSandboxModels(ctx, service.pool, identity.OrganizationID)
	if err != nil {
		return nil, sandboxError("list the models", err)
	}
	out := &paasv1.ListSandboxModelsResponse{}
	for _, m := range all {
		out.Models = append(out.Models, modelToProto(m))
	}
	return out, nil
}

func (service SandboxService) ConnectSandboxModel(ctx context.Context, request *paasv1.ConnectSandboxModelRequest) (*paasv1.ConnectSandboxModelResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	m, err := db.ConnectSandboxModel(ctx, service.pool, identity.OrganizationID,
		db.SandboxModel{Name: request.GetName(), Provider: request.GetProvider(), Address: request.GetAddress(), PerMinute: request.GetRequestsPerMinute()},
		request.GetKey(), request.GetDailyTokens(), request.GetNoBudget(), actorOf(identity))
	if err == nil {
		err = service.checkModel(ctx, identity.OrganizationID, &m)
	}
	if err != nil {
		return nil, sandboxError("connect a model", err)
	}
	return &paasv1.ConnectSandboxModelResponse{Model: modelToProto(m)}, nil
}

func (service SandboxService) ChangeSandboxModel(ctx context.Context, request *paasv1.ChangeSandboxModelRequest) (*paasv1.ChangeSandboxModelResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	m, again, err := db.ChangeSandboxModel(ctx, service.pool, identity.OrganizationID, request.GetId(),
		db.ModelChange{Name: request.Name, Address: request.Address, Key: request.Key, PerMinute: request.RequestsPerMinute}, actorOf(identity))
	if err == nil && again {
		err = service.checkModel(ctx, identity.OrganizationID, &m)
	}
	if err != nil {
		return nil, sandboxError("change a model", err)
	}
	return &paasv1.ChangeSandboxModelResponse{Model: modelToProto(m)}, nil
}

// checkModel asks the provider for its list of models, which costs nothing. A provider that does not answer is not an
// error: the key is saved, and the first request of a sandbox says if it is good.
func (service SandboxService) checkModel(ctx context.Context, org string, m *db.SandboxModel) error {
	kept, key, err := db.SandboxModelKey(ctx, service.pool, org, m.ID)
	if err != nil {
		return err
	}
	m.State, m.Message = askForModels(ctx, kept, key)
	return db.SetSandboxModelState(ctx, service.pool, org, kept, m.State, m.Message)
}

func askForModels(ctx context.Context, m db.SandboxModel, key string) (state, message string) {
	const unknown = "the panel could not ask the provider: the first request of a sandbox will say if the key is good"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Address+"/models", nil)
	if err != nil {
		return db.ModelChecking, unknown
	}
	if header, value := db.ModelHeader(m.Provider, key); header != "" {
		request.Header.Set(header, value)
	}
	if m.Provider == db.ModelAnthropic {
		request.Header.Set("anthropic-version", "2023-06-01")
	}
	client := gitssrf.PolicyFromEnv().HTTPClient(10 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // It would take the key with it.
	response, err := client.Do(request)
	if err != nil {
		return db.ModelChecking, unknown
	}
	defer response.Body.Close()
	_, _ = io.CopyN(io.Discard, response.Body, 1<<20)
	return db.StateOfModelCheck(int32(response.StatusCode))
}

func (service SandboxService) DisconnectSandboxModel(ctx context.Context, request *paasv1.DisconnectSandboxModelRequest) (*paasv1.DisconnectSandboxModelResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	if err := db.DisconnectSandboxModel(ctx, service.pool, identity.OrganizationID, request.GetId(), actorOf(identity)); err != nil {
		return nil, sandboxError("disconnect a model", err)
	}
	return &paasv1.DisconnectSandboxModelResponse{}, nil
}

func (service SandboxService) SetSandboxModelBudget(ctx context.Context, request *paasv1.SetSandboxModelBudgetRequest) (*paasv1.SetSandboxModelBudgetResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	b := request.GetBudget()
	m, err := db.SetSandboxModelBudget(ctx, service.pool, identity.OrganizationID, request.GetModelId(),
		db.ModelBudget{ID: b.GetId(), Scope: b.GetScope(), ProjectID: b.GetProjectId(), Unit: b.GetUnit(), Period: b.GetPeriod(), Limit: b.GetLimit()}, actorOf(identity))
	if err != nil {
		return nil, sandboxError("change a budget", err)
	}
	return &paasv1.SetSandboxModelBudgetResponse{Model: modelToProto(m)}, nil
}

func (service SandboxService) SetSandboxModelPrices(ctx context.Context, request *paasv1.SetSandboxModelPricesRequest) (*paasv1.SetSandboxModelPricesResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	var prices []db.ModelPrice
	for _, p := range request.GetPrices() {
		prices = append(prices, db.ModelPrice{Model: p.GetModel(), Input: p.GetInput(), Cached: p.GetCached(), Output: p.GetOutput()})
	}
	m, err := db.SetSandboxModelPrices(ctx, service.pool, identity.OrganizationID, request.GetModelId(), prices, actorOf(identity))
	if err != nil {
		return nil, sandboxError("change the prices of a model", err)
	}
	return &paasv1.SetSandboxModelPricesResponse{Model: modelToProto(m)}, nil
}

func (service SandboxService) ListSandboxModelUsage(ctx context.Context, request *paasv1.ListSandboxModelUsageRequest) (*paasv1.ListSandboxModelUsageResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	to := time.Now()
	if request.GetTo() > 0 {
		to = time.Unix(request.GetTo(), 0)
	}
	from := to.AddDate(0, 0, -13)
	if request.GetFrom() > 0 {
		from = time.Unix(request.GetFrom(), 0)
	}
	all, err := db.ListSandboxModelUsage(ctx, service.pool, identity.OrganizationID, request.GetModelId(), from, to, request.GetBy())
	if err != nil {
		return nil, sandboxError("what the models used", err)
	}
	out := &paasv1.ListSandboxModelUsageResponse{}
	for _, u := range all {
		out.Usage = append(out.Usage, &paasv1.SandboxModelUsage{Day: u.Day, SandboxId: u.SandboxID, SandboxName: u.SandboxName, ProjectId: u.ProjectID, Model: u.Model, Tokens: modelTokensToProto(u.Tokens)})
	}
	return out, nil
}

// StartModelCall and EndModelCall are for the agent, around each request of a sandbox to its model.
func (service AgentService) StartModelCall(ctx context.Context, request *paasv1.StartModelCallRequest) (*paasv1.StartModelCallResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	answer, err := db.StartModelCall(ctx, service.pool, node.OrganizationID, node.ID, db.ModelAsk{
		SandboxID: request.GetSandboxId(), Method: request.GetMethod(), Path: request.GetPath(), Model: request.GetModel(),
		RequestBytes: request.GetRequestBytes(), MaxOutput: request.GetMaxOutput(),
	})
	if err != nil {
		return nil, internalError("a request to a model", err)
	}
	return &paasv1.StartModelCallResponse{
		Status: answer.Status, Message: answer.Message, Reason: answer.Code, RetrySeconds: int32(answer.Retry.Seconds()),
		CallId: answer.CallID, Url: answer.URL, Header: answer.Header, Value: answer.Value,
	}, nil
}

func (service AgentService) EndModelCall(ctx context.Context, request *paasv1.EndModelCallRequest) (*paasv1.EndModelCallResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	err = db.EndModelCall(ctx, service.pool, node.OrganizationID, node.ID, db.ModelEnd{
		CallID: request.GetCallId(), Status: request.GetStatus(), Known: request.GetKnown(), Input: request.GetInput(), Cached: request.GetCached(), Output: request.GetOutput(),
	})
	if err != nil {
		return nil, internalError("the end of a request to a model", err)
	}
	return &paasv1.EndModelCallResponse{}, nil
}
