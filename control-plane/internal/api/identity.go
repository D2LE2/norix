package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func identityFailure(operation string, err error) error {
	switch {
	case errors.Is(err, db.ErrIdentityNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, db.ErrIdentity):
		return failedPrecondition(err.Error())
	default:
		return internalError(operation, err)
	}
}

func identityToProto(i db.WorkloadIdentity) *paasv1.WorkloadIdentity {
	return &paasv1.WorkloadIdentity{Issuer: i.Issuer, Subject: i.Subject, Audience: i.Audience}
}

func (service WorkloadService) GetWorkloadIdentity(ctx context.Context, request *paasv1.GetWorkloadIdentityRequest) (*paasv1.GetWorkloadIdentityResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	out, err := db.GetWorkloadIdentity(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId())
	if err != nil {
		return nil, identityFailure("read the identity of the app", err)
	}
	return &paasv1.GetWorkloadIdentityResponse{Identity: identityToProto(out)}, nil
}

func (service WorkloadService) SetWorkloadIdentity(ctx context.Context, request *paasv1.SetWorkloadIdentityRequest) (*paasv1.SetWorkloadIdentityResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	out, err := db.SetWorkloadIdentity(ctx, service.pool, identity.OrganizationID, request.GetWorkloadId(), request.GetAudience(), actorOf(identity))
	if err != nil {
		return nil, identityFailure("change the identity of the app", err)
	}
	return &paasv1.SetWorkloadIdentityResponse{Identity: identityToProto(out)}, nil
}

func (service WorkloadService) RotateIdentityKeys(ctx context.Context, _ *paasv1.RotateIdentityKeysRequest) (*paasv1.RotateIdentityKeysResponse, error) {
	identity, ok := SessionFromContext(ctx)
	if err := requireSession(identity, ok); err != nil {
		return nil, err
	}
	if err := requireMutator(identity); err != nil {
		return nil, err
	}
	if err := db.RotateIdentityKeys(ctx, service.pool, identity.OrganizationID, actorOf(identity)); err != nil {
		return nil, identityFailure("rotate the identity keys", err)
	}
	return &paasv1.RotateIdentityKeysResponse{}, nil
}

func (service AgentService) IdentityTokens(ctx context.Context, request *paasv1.IdentityTokensRequest) (*paasv1.IdentityTokensResponse, error) {
	node, err := thisNode(ctx, "")
	if err != nil {
		return nil, err
	}
	tokens, err := db.IdentityTokens(ctx, service.pool, node.OrganizationID, node.ID, request.GetIds())
	if err != nil {
		return nil, identityFailure("sign the identity tokens", err)
	}
	out := &paasv1.IdentityTokensResponse{}
	for _, token := range tokens {
		out.Tokens = append(out.Tokens, &paasv1.IdentityToken{Id: token.ID, Token: token.Token, ExpiresAt: token.ExpiresAt.Unix()})
	}
	return out, nil
}

// identityKeys answers with the keys of the organization in the address. Without keys, it does not exist.
func identityKeys(response http.ResponseWriter, request *http.Request, systemPool *pgxpool.Pool) (tenantID string, keys []json.RawMessage, ok bool) {
	var id pgtype.UUID
	if err := id.Scan(request.PathValue("organizationID")); err == nil && id.Valid {
		tenantID = id.String()
		if keys, err = db.IdentityKeys(request.Context(), systemPool, tenantID); err != nil {
			http.Error(response, internalError("identity keys", err).Error(), http.StatusInternalServerError)
			return "", nil, false
		}
	}
	if len(keys) == 0 {
		http.NotFound(response, request)
		return "", nil, false
	}
	response.Header().Set("Cache-Control", "public, max-age=300")
	return tenantID, keys, true
}

// IdentityKeysHandler gives the public keys to anybody: with them, a cloud checks a token.
func IdentityKeysHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if _, keys, ok := identityKeys(response, request, systemPool); ok {
			writeJSON(response, map[string]any{"keys": keys})
		}
	}
}

// IdentityDiscoveryHandler is what OpenID Connect asks first.
func IdentityDiscoveryHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		tenantID, _, ok := identityKeys(response, request, systemPool)
		if !ok {
			return
		}
		issuer, err := db.IdentityIssuer(tenantID)
		if err != nil {
			http.NotFound(response, request)
			return
		}
		writeJSON(response, map[string]any{
			"issuer": issuer, "jwks_uri": issuer + "/jwks", "response_types_supported": []string{"id_token"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
			"claims_supported": []string{"iss", "sub", "aud", "exp", "iat", "nbf", "jti", "organization_id", "project_id", "project_name", "environment", "app_id", "app_name", "sandbox_id", "sandbox_name"},
		})
	}
}
