package api

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/samlauth"
	"github.com/crewjam/saml"
	"github.com/jackc/pgx/v5/pgxpool"
)

func samlProviderSP(request *http.Request, provider db.SSOProvider) (*saml.ServiceProvider, error) {
	xmlRaw := strings.TrimSpace(provider.Metadata[samlauth.MetaIDPMetadataXML])
	if xmlRaw == "" {
		return nil, fmt.Errorf("saml provider has no imported idp metadata")
	}
	imported, err := samlauth.ParseIdPMetadata([]byte(xmlRaw))
	if err != nil {
		return nil, err
	}
	return samlauth.BuildServiceProvider(publicBaseURL(request), provider.ID, imported.Descriptor)
}

// SAMLProvidersHandler lists enabled SAML providers for the login UI.
func SAMLProvidersHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := db.ListEnabledSAMLProviders(request.Context(), systemPool)
		if err != nil {
			http.Error(response, "could not list providers", http.StatusInternalServerError)
			return
		}
		type publicProvider struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		}
		out := make([]publicProvider, 0, len(items))
		for _, item := range items {
			out = append(out, publicProvider{ID: item.ID, Name: item.Name, Kind: "saml"})
		}
		response.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(response).Encode(out)
	}
}

// SAMLMetadataHandler returns SP metadata for one provider (register this URL at the IdP).
func SAMLMetadataHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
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
		if err != nil || provider.Kind != "saml" {
			http.Error(response, "saml provider not found", http.StatusNotFound)
			return
		}
		sp, err := samlProviderSP(request, provider)
		if err != nil {
			http.Error(response, "saml provider misconfigured: "+err.Error(), http.StatusFailedDependency)
			return
		}
		buf, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
		if err != nil {
			http.Error(response, "could not render metadata", http.StatusInternalServerError)
			return
		}
		response.Header().Set("Content-Type", "application/samlmetadata+xml; charset=utf-8")
		_, _ = response.Write([]byte(xml.Header))
		_, _ = response.Write(buf)
	}
}

// SAMLStartHandler redirects the browser to the IdP SSO endpoint.
func SAMLStartHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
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
		if err != nil || !provider.Enabled || provider.Kind != "saml" {
			http.Error(response, "saml provider not found or disabled", http.StatusNotFound)
			return
		}
		sp, err := samlProviderSP(request, provider)
		if err != nil {
			http.Error(response, "saml provider misconfigured: "+err.Error(), http.StatusFailedDependency)
			return
		}
		binding := saml.HTTPRedirectBinding
		idpURL := sp.GetSSOBindingLocation(binding)
		if idpURL == "" {
			binding = saml.HTTPPostBinding
			idpURL = sp.GetSSOBindingLocation(binding)
		}
		if idpURL == "" {
			http.Error(response, "idp has no SSO binding", http.StatusFailedDependency)
			return
		}
		authReq, err := sp.MakeAuthenticationRequest(idpURL, binding, saml.HTTPPostBinding)
		if err != nil {
			http.Error(response, "could not build authn request: "+err.Error(), http.StatusInternalServerError)
			return
		}
		relayState, err := loginState(request)
		if err != nil {
			http.Error(response, "could not create relay state", http.StatusInternalServerError)
			return
		}
		if err := db.StoreOIDCLoginState(request.Context(), systemPool, db.OIDCLoginState{
			State:          relayState,
			Nonce:          authReq.ID,
			ProviderID:     provider.ID,
			OrganizationID: provider.OrganizationID,
			ExpiresAt:      time.Now().UTC().Add(10 * time.Minute),
		}); err != nil {
			http.Error(response, "could not persist saml state", http.StatusInternalServerError)
			return
		}
		if binding == saml.HTTPRedirectBinding {
			redirectURL, err := authReq.Redirect(relayState, sp)
			if err != nil {
				http.Error(response, "could not build redirect: "+err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(response, request, redirectURL.String(), http.StatusFound)
			return
		}
		response.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = response.Write(authReq.Post(relayState))
	}
}

// SAMLACSHandler accepts the IdP assertion (HTTP-POST), creates a session, redirects to web UI.
func SAMLACSHandler(systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := request.ParseForm(); err != nil {
			http.Error(response, "invalid form", http.StatusBadRequest)
			return
		}
		providerID := strings.TrimSpace(request.URL.Query().Get("provider_id"))
		if providerID == "" {
			providerID = strings.TrimSpace(request.FormValue("provider_id"))
		}
		if providerID == "" {
			http.Error(response, "provider_id is required", http.StatusBadRequest)
			return
		}
		provider, err := db.GetSSOProviderByID(request.Context(), systemPool, providerID)
		if err != nil || !provider.Enabled || provider.Kind != "saml" {
			http.Error(response, "saml provider not found or disabled", http.StatusNotFound)
			return
		}
		sp, err := samlProviderSP(request, provider)
		if err != nil {
			http.Error(response, "saml provider misconfigured: "+err.Error(), http.StatusFailedDependency)
			return
		}

		relayState := strings.TrimSpace(request.FormValue("RelayState"))
		if relayState == "" {
			// The person started at the identity provider. Its answer does not say which browser asked, so the
			// panel asks again: the person has already signed in there and sees nothing (#678).
			http.Redirect(response, request, webOrigin()+"/login?saml="+url.QueryEscape(provider.ID), http.StatusSeeOther)
			return
		}
		loginState, err := db.ConsumeOIDCLoginState(request.Context(), systemPool, relayState)
		if err != nil {
			http.Error(response, "invalid or expired saml relay state", http.StatusBadRequest)
			return
		}
		if loginState.ProviderID != provider.ID {
			http.Error(response, "saml relay state provider mismatch", http.StatusBadRequest)
			return
		}

		assertion, err := sp.ParseResponse(request, []string{loginState.Nonce})
		if err != nil {
			http.Error(response, "saml assertion invalid: "+err.Error(), http.StatusUnauthorized)
			return
		}
		email, name, err := samlauth.EmailAndName(assertion)
		if err != nil {
			http.Error(response, err.Error(), http.StatusBadRequest)
			return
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
		http.Redirect(response, request, signedInURL(sessionToken, relayState), http.StatusFound)
	}
}
