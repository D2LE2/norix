package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

func publicBaseURL(request *http.Request) string {
	if base := strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_PUBLIC_URL")), "/"); base != "" {
		return base
	}
	scheme := "http"
	if request.TLS != nil || strings.EqualFold(request.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := request.Host
	if host == "" {
		host = "127.0.0.1:8080"
	}
	return scheme + "://" + host
}

func webOrigin() string {
	if origin := strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_WEB_ORIGIN")), "/"); origin != "" {
		return origin
	}
	if origin := strings.TrimRight(strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")), "/"); origin != "" {
		parts := strings.Split(origin, ",")
		if len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}
	return "http://127.0.0.1:5173"
}

func oidcRedirectURI(request *http.Request) string {
	return publicBaseURL(request) + "/auth/oidc/callback"
}

func randomURLToken(nbytes int) (string, error) {
	buf := make([]byte, nbytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// loginState also has the number that the browser chose, so that only that browser enters at the end (#678).
func loginState(request *http.Request) (string, error) {
	state, err := randomURLToken(32)
	if browser := request.URL.Query().Get("browser"); browserNumber.MatchString(browser) {
		state += "." + browser
	}
	return state, err
}

var browserNumber = regexp.MustCompile(`^[0-9a-f]{32}$`)

// signedInURL is the page of the panel that saves the session. After the #, no server or proxy sees the token.
func signedInURL(token, state string) string {
	_, browser, _ := strings.Cut(state, ".")
	return webOrigin() + "/login#" + url.Values{"sso_token": {token}, "browser": {browser}}.Encode()
}

// OIDCProvidersHandler lists enabled OIDC providers for the login UI (no secrets).
func OIDCProvidersHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := db.ListEnabledOIDCProviders(request.Context(), systemPool)
		if err != nil {
			http.Error(response, "could not list providers", http.StatusInternalServerError)
			return
		}
		type publicProvider struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		out := make([]publicProvider, 0, len(items))
		for _, item := range items {
			out = append(out, publicProvider{ID: item.ID, Name: item.Name})
		}
		response.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(response).Encode(out)
	}
}

// OIDCStartHandler redirects the browser to the IdP authorization endpoint.
func OIDCStartHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		providerID := strings.TrimSpace(request.URL.Query().Get("provider_id"))
		if providerID == "" {
			http.Error(response, "provider_id is required", http.StatusBadRequest)
			return
		}
		provider, err := db.GetSSOProviderByID(request.Context(), systemPool, providerID)
		if err != nil || !provider.Enabled || provider.Kind != "oidc" {
			http.Error(response, "oidc provider not found or disabled", http.StatusNotFound)
			return
		}
		if provider.IssuerURL == "" || provider.ClientID == "" {
			http.Error(response, "oidc provider is misconfigured", http.StatusFailedDependency)
			return
		}
		if provider.ClientSecret == "" {
			http.Error(response, "oidc client secret is not configured", http.StatusFailedDependency)
			return
		}

		oauth2Config, verifier, err := buildOIDCConfig(request.Context(), provider, oidcRedirectURI(request))
		if err != nil {
			http.Error(response, "oidc discovery failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		_ = verifier

		state, err := loginState(request)
		if err != nil {
			http.Error(response, "could not create state", http.StatusInternalServerError)
			return
		}
		nonce, err := randomURLToken(32)
		if err != nil {
			http.Error(response, "could not create nonce", http.StatusInternalServerError)
			return
		}
		if err := db.StoreOIDCLoginState(request.Context(), systemPool, db.OIDCLoginState{
			State:          state,
			Nonce:          nonce,
			ProviderID:     provider.ID,
			OrganizationID: provider.OrganizationID,
			ExpiresAt:      time.Now().UTC().Add(10 * time.Minute),
		}); err != nil {
			http.Error(response, "could not persist oidc state", http.StatusInternalServerError)
			return
		}

		authURL := oauth2Config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.AccessTypeOffline)
		http.Redirect(response, request, authURL, http.StatusFound)
	}
}

// OIDCCallbackHandler exchanges the authorization code, creates a session, and redirects to the web UI.
func OIDCCallbackHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if errMsg := request.URL.Query().Get("error"); errMsg != "" {
			desc := request.URL.Query().Get("error_description")
			http.Error(response, fmt.Sprintf("oidc error: %s (%s)", errMsg, desc), http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(request.URL.Query().Get("code"))
		stateToken := strings.TrimSpace(request.URL.Query().Get("state"))
		if code == "" || stateToken == "" {
			http.Error(response, "code and state are required", http.StatusBadRequest)
			return
		}
		loginState, err := db.ConsumeOIDCLoginState(request.Context(), systemPool, stateToken)
		if err != nil {
			http.Error(response, "invalid or expired oidc state", http.StatusBadRequest)
			return
		}
		provider, err := db.GetSSOProviderByID(request.Context(), systemPool, loginState.ProviderID)
		if err != nil || !provider.Enabled || provider.Kind != "oidc" {
			http.Error(response, "oidc provider not found or disabled", http.StatusNotFound)
			return
		}

		oauth2Config, verifier, err := buildOIDCConfig(request.Context(), provider, oidcRedirectURI(request))
		if err != nil {
			http.Error(response, "oidc discovery failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		token, err := oauth2Config.Exchange(oidcContext(request.Context()), code)
		if err != nil {
			http.Error(response, "oidc token exchange failed", http.StatusBadGateway)
			return
		}
		rawIDToken, ok := token.Extra("id_token").(string)
		if !ok || rawIDToken == "" {
			http.Error(response, "oidc id_token missing", http.StatusBadGateway)
			return
		}
		idToken, err := verifier.Verify(request.Context(), rawIDToken)
		if err != nil {
			http.Error(response, "oidc id_token verification failed", http.StatusUnauthorized)
			return
		}
		if idToken.Nonce != loginState.Nonce {
			http.Error(response, "oidc nonce mismatch", http.StatusUnauthorized)
			return
		}

		var claims struct {
			Email             string `json:"email"`
			EmailVerified     any    `json:"email_verified"` // some providers send the text "false"
			Name              string `json:"name"`
			PreferredUsername string `json:"preferred_username"`
		}
		if err := idToken.Claims(&claims); err != nil {
			http.Error(response, "oidc claims decode failed", http.StatusBadGateway)
			return
		}
		email := strings.TrimSpace(strings.ToLower(claims.Email))
		// The email decides the account, so it must be one that the provider answers for. The person can often
		// choose preferred_username, so it is never used as an email (#660).
		if email == "" {
			http.Error(response, "Your identity provider did not send your email. Ask its administrator to add the \"email\" claim to the ID token.", http.StatusBadRequest)
			return
		}
		if verified := claims.EmailVerified; verified != nil && !strings.EqualFold(fmt.Sprint(verified), "true") {
			http.Error(response, "Your identity provider says that your email is not verified. Verify it there, or ask its administrator to mark it as verified, and sign in again.", http.StatusForbidden)
			return
		}
		name := strings.TrimSpace(claims.Name)
		if name == "" {
			name = claims.PreferredUsername
		}

		user, err := db.FindOrCreateSSOUser(request.Context(), systemPool, provider.OrganizationID, email, name)
		if err != nil {
			http.Error(response, "could not provision user", http.StatusInternalServerError)
			return
		}

		sessionToken, tokenHash, err := auth.NewSessionToken()
		if err != nil {
			http.Error(response, "could not create session", http.StatusInternalServerError)
			return
		}
		expiresAt := time.Now().UTC().Add(12 * time.Hour)
		if err := db.CreateSession(request.Context(), systemPool, user.OrganizationID, user.ID, tokenHash, expiresAt); err != nil {
			http.Error(response, "could not create session", http.StatusInternalServerError)
			return
		}

		http.Redirect(response, request, signedInURL(sessionToken, stateToken), http.StatusFound)
	}
}

// oidcContext keeps the requests to the identity provider away from this machine and from the metadata
// address of a cloud provider. A provider inside the private network of a company is normal.
func oidcContext(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, gitssrf.PolicyFromEnv().WithPrivateNetworks().HTTPClient(15*time.Second))
}

func buildOIDCConfig(ctx context.Context, provider db.SSOProvider, redirectURI string) (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	issuer := strings.TrimRight(strings.TrimSpace(provider.IssuerURL), "/")
	oidcProvider, err := oidc.NewProvider(oidcContext(ctx), issuer)
	if err != nil {
		return nil, nil, err
	}
	oauth2Config := &oauth2.Config{
		ClientID:     provider.ClientID,
		ClientSecret: provider.ClientSecret,
		RedirectURL:  redirectURI,
		Endpoint:     oidcProvider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	verifier := oidcProvider.Verifier(&oidc.Config{ClientID: provider.ClientID})
	return oauth2Config, verifier, nil
}
