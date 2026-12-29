package api

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"html"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/crewjam/saml"
)

func serve(handler http.Handler, method, target string, form url.Values) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

const testBrowser = "0123456789abcdef0123456789abcdef"

// signedInAs reads the session that the panel receives after the identity provider.
func (f *apiFixture) signedInAs(response *httptest.ResponseRecorder) auth.SessionIdentity {
	f.t.Helper()
	target, err := response.Result().Location()
	if err != nil || response.Code != http.StatusFound {
		f.t.Fatalf("sign in: %d %s", response.Code, response.Body)
	}
	// The logs of a proxy have the query, and the panel only accepts the browser that started (#678).
	after, err := url.ParseQuery(target.Fragment)
	f.must(err)
	if target.RawQuery != "" || after.Get("browser") != testBrowser {
		f.t.Fatalf("address after the sign-in: query %q, browser %q", target.RawQuery, after.Get("browser"))
	}
	identity, err := findActiveSession(f.ctx, f.system, auth.HashSessionToken(after.Get("sso_token")))
	f.must(err)
	return identity
}

func (f *apiFixture) saveProvider(kind string, fields map[string]any) (id string) {
	f.t.Helper()
	_, owner := f.login(f.org, "owner")
	fields["name"], fields["kind"], fields["enabled"] = "company", kind, true
	const secret = "a-secret-of-the-company"
	body, err := json.Marshal(map[string]any{"provider": fields, "clientSecret": secret})
	f.must(err)
	code, saved := f.call(owner, "TeamService/UpsertSSOProvider", string(body))
	if code != 200 {
		f.t.Fatalf("save the provider: %d %s", code, saved)
	}
	_, list := f.call(owner, "TeamService/ListSSOProviders", `{}`)
	public := serve(SAMLProvidersHandler(f.system), "GET", "/", nil).Body.String() + serve(OIDCProvidersHandler(f.system), "GET", "/", nil).Body.String()
	if answer := saved + list + public; strings.Contains(answer, secret) || strings.Contains(answer, "X509Certificate") {
		f.t.Fatalf("the API shows the secret or the certificate of the provider: %s", answer)
	}
	f.must(f.system.QueryRow(f.ctx, `SELECT id::text FROM sso_providers WHERE organization_id = $1::uuid`, f.org).Scan(&id))
	return id
}

// samlCompany is an identity provider that signs in everybody as one email.
type samlCompany struct {
	idp   *saml.IdentityProvider
	sp    saml.EntityDescriptor
	email string
}

func (c *samlCompany) GetSession(http.ResponseWriter, *http.Request, *saml.IdpAuthnRequest) *saml.Session {
	return &saml.Session{ID: "1", CreateTime: time.Now(), ExpireTime: time.Now().Add(time.Hour), Index: "1",
		NameID: c.email, UserEmail: c.email, UserCommonName: "Ada"}
}

func (c *samlCompany) GetServiceProvider(_ *http.Request, id string) (*saml.EntityDescriptor, error) {
	if id != c.sp.EntityID {
		return nil, os.ErrNotExist
	}
	return &c.sp, nil
}

func newSAMLCompany(t *testing.T, email string) *samlCompany {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	raw, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	c := &samlCompany{email: email}
	c.idp = &saml.IdentityProvider{Key: key, Certificate: cert,
		MetadataURL: url.URL{Scheme: "https", Host: "idp.test", Path: "/metadata"}, SSOURL: url.URL{Scheme: "https", Host: "idp.test", Path: "/sso"},
		SessionProvider: c, ServiceProviderProvider: c}
	return c
}

func TestSAMLSignIn(t *testing.T) {
	f := newAPIFixture(t)
	t.Setenv("NORIX_PUBLIC_URL", "https://norix.test")
	company := newSAMLCompany(t, "Ada."+f.stamp+"@Example.com")
	metadata, err := xml.Marshal(company.idp.Metadata())
	f.must(err)
	id := f.saveProvider("saml", map[string]any{"metadata": map[string]string{"idp_metadata_xml": string(metadata)}})
	f.must(xml.Unmarshal(serve(SAMLMetadataHandler(f.system), "GET", "/?provider_id="+id, nil).Body.Bytes(), &company.sp))

	acs := func(form url.Values) *httptest.ResponseRecorder {
		return serve(SAMLACSHandler(f.system), "POST", "https://norix.test/auth/saml/acs?provider_id="+id, form)
	}
	// answer goes to the identity provider and returns the form that it sends to Norix.
	answer := func(from *samlCompany) url.Values {
		t.Helper()
		start := serve(SAMLStartHandler(f.system), "GET", "/?browser="+testBrowser+"&provider_id="+id, nil)
		page := httptest.NewRecorder()
		from.idp.ServeSSO(page, httptest.NewRequest("GET", start.Header().Get("Location"), nil))
		form := url.Values{}
		for _, name := range []string{"SAMLResponse", "RelayState"} {
			field := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(page.Body.String())
			if field == nil {
				t.Fatalf("no %s from the identity provider: %d %s", name, page.Code, page.Body)
			}
			form.Set(name, html.UnescapeString(field[1]))
		}
		return form
	}

	good := answer(company)
	first := f.signedInAs(acs(good))
	if first.OrganizationID != f.org || first.Role != "member" || first.Email != strings.ToLower(company.email) {
		t.Fatalf("identity = %+v", first)
	}
	// A sign-in that starts at the identity provider starts again from the panel.
	alone := acs(url.Values{"SAMLResponse": good["SAMLResponse"]})
	if to := alone.Header().Get("Location"); alone.Code != http.StatusSeeOther || !strings.HasSuffix(to, "/login?saml="+id) {
		t.Errorf("without RelayState: %d %s", alone.Code, to)
	}
	if again := acs(good); again.Code != http.StatusBadRequest {
		t.Errorf("the same answer works twice: %d", again.Code)
	}
	if second := f.signedInAs(acs(answer(company))); second.UserID != first.UserID {
		t.Errorf("the second sign-in made another account: %+v", second)
	}

	forger := newSAMLCompany(t, company.email)
	forger.sp = company.sp
	if forged := acs(answer(forger)); forged.Code != http.StatusUnauthorized {
		t.Errorf("signed with another key: %d %s", forged.Code, forged.Body)
	}
	_, err = f.system.Exec(f.ctx, `UPDATE sso_providers SET enabled = FALSE WHERE id = $1::uuid`, id)
	f.must(err)
	if off := acs(url.Values{}); off.Code != http.StatusNotFound {
		t.Errorf("a provider that is off: %d", off.Code)
	}
}

func TestOIDCSignIn(t *testing.T) {
	f := newAPIFixture(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	f.must(err)
	segment := func(value any) string {
		raw, err := json.Marshal(value)
		f.must(err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	email, nonce, signer := "grace."+f.stamp+"@example.com", "", key
	identity := map[string]any{"email": email, "email_verified": true}
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": "AQAB"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		claims := map[string]any{"iss": issuer, "aud": "norix", "sub": "1", "exp": time.Now().Add(time.Minute).Unix(), "nonce": nonce, "name": "Grace"}
		for name, value := range identity {
			claims[name] = value
		}
		unsigned := segment(map[string]string{"alg": "RS256", "kid": "1"}) + "." + segment(claims)
		sum := sha256.Sum256([]byte(unsigned))
		signature, err := rsa.SignPKCS1v15(rand.Reader, signer, crypto.SHA256, sum[:])
		if err != nil {
			t.Error(err)
		}
		writeJSON(w, map[string]string{"access_token": "x", "token_type": "Bearer", "id_token": unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	issuer = server.URL
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	id := f.saveProvider("oidc", map[string]any{"issuerUrl": issuer, "clientId": "norix"})

	// start opens the identity provider and returns the state that comes back with its answer.
	start := func() (state string) {
		t.Helper()
		target, err := serve(OIDCStartHandler(f.system), "GET", "/?browser="+testBrowser+"&provider_id="+id, nil).Result().Location()
		f.must(err)
		nonce = target.Query().Get("nonce")
		return target.Query().Get("state")
	}
	callback := func(state string) *httptest.ResponseRecorder {
		return serve(OIDCCallbackHandler(f.system), "GET", "/?code=1&state="+url.QueryEscape(state), nil)
	}

	state := start()
	first := f.signedInAs(callback(state))
	if first.OrganizationID != f.org || first.Role != "member" || first.Email != email {
		t.Fatalf("identity = %+v", first)
	}
	if again := callback(state); again.Code != http.StatusBadRequest {
		t.Errorf("the same answer works twice: %d", again.Code)
	}
	// The account exists now: only an email that the provider answers for opens it (#660).
	for _, c := range []struct {
		name     string
		identity map[string]any
		code     int
	}{
		{"not verified", map[string]any{"email": email, "email_verified": false}, http.StatusForbidden},
		{"not verified, as text", map[string]any{"email": email, "email_verified": "false"}, http.StatusForbidden},
		{"verified, as text", map[string]any{"email": email, "email_verified": "true"}, http.StatusFound},
		{"the provider does not say", map[string]any{"email": email}, http.StatusFound},
		{"only a user name", map[string]any{"preferred_username": email}, http.StatusBadRequest},
	} {
		identity = c.identity
		if got := callback(start()); got.Code != c.code || (c.code != http.StatusFound && got.Header().Get("Location") != "") {
			t.Errorf("%s: %d %s", c.name, got.Code, got.Body)
		}
	}
	identity = map[string]any{"email": email, "email_verified": true}

	state = start()
	nonce = "of another sign-in"
	if other := callback(state); other.Code != http.StatusUnauthorized {
		t.Errorf("another nonce: %d", other.Code)
	}
	state = start()
	signer, err = rsa.GenerateKey(rand.Reader, 2048)
	f.must(err)
	if forged := callback(state); forged.Code != http.StatusUnauthorized {
		t.Errorf("signed with another key: %d", forged.Code)
	}
	var people int
	f.must(f.system.QueryRow(f.ctx, `SELECT count(*) FROM users WHERE email_normalized = $1`, email).Scan(&people))
	if people != 1 {
		t.Errorf("accounts = %d", people)
	}
}
