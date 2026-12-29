package samlauth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/crewjam/saml"
)

var (
	spMu   sync.Mutex
	spKey  *rsa.PrivateKey
	spCert *x509.Certificate
)

// LoadOrGenerateSPKey loads NORIX_SAML_SP_KEY_PEM + NORIX_SAML_SP_CERT_PEM, or
// generates an ephemeral RSA keypair (dev-only; set env for production).
func LoadOrGenerateSPKey() (*rsa.PrivateKey, *x509.Certificate, error) {
	spMu.Lock()
	defer spMu.Unlock()
	if spKey != nil && spCert != nil {
		return spKey, spCert, nil
	}
	keyPEM := strings.TrimSpace(os.Getenv("NORIX_SAML_SP_KEY_PEM"))
	certPEM := strings.TrimSpace(os.Getenv("NORIX_SAML_SP_CERT_PEM"))
	if keyPEM != "" && certPEM != "" {
		key, err := parseRSAPrivateKey(keyPEM)
		if err != nil {
			return nil, nil, fmt.Errorf("NORIX_SAML_SP_KEY_PEM: %w", err)
		}
		cert, err := parseCertificate(certPEM)
		if err != nil {
			return nil, nil, fmt.Errorf("NORIX_SAML_SP_CERT_PEM: %w", err)
		}
		spKey, spCert = key, cert
		return spKey, spCert, nil
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "norix-saml-sp", Organization: []string{"Norix"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	spKey, spCert = key, cert
	return spKey, spCert, nil
}

func parseRSAPrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, fmt.Errorf("no PEM block")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA private key")
	}
	return key, nil
}

func parseCertificate(pemData string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, fmt.Errorf("no PEM block")
	}
	return x509.ParseCertificate(block.Bytes)
}

// BuildServiceProvider constructs a crewjam SP for one IdP + ACS/metadata URLs.
func BuildServiceProvider(baseURL, providerID string, idp *saml.EntityDescriptor) (*saml.ServiceProvider, error) {
	if idp == nil {
		return nil, fmt.Errorf("idp metadata required")
	}
	key, cert, err := LoadOrGenerateSPKey()
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(baseURL, "/")
	metaURL, err := url.Parse(base + "/auth/saml/metadata?provider_id=" + url.QueryEscape(providerID))
	if err != nil {
		return nil, err
	}
	acsURL, err := url.Parse(base + "/auth/saml/acs?provider_id=" + url.QueryEscape(providerID))
	if err != nil {
		return nil, err
	}
	return &saml.ServiceProvider{
		EntityID:          metaURL.String(),
		Key:               key,
		Certificate:       cert,
		MetadataURL:       *metaURL,
		AcsURL:            *acsURL,
		IDPMetadata:       idp,
		AllowIDPInitiated: true,
	}, nil
}

// EmailAndName extracts identity claims from a SAML assertion.
func EmailAndName(assertion *saml.Assertion) (email, name string, err error) {
	if assertion == nil {
		return "", "", fmt.Errorf("assertion is nil")
	}
	attrs := map[string]string{}
	for _, stmt := range assertion.AttributeStatements {
		for _, attr := range stmt.Attributes {
			if len(attr.Values) == 0 {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(attr.Name))
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(attr.FriendlyName))
			}
			attrs[key] = strings.TrimSpace(attr.Values[0].Value)
			if attr.FriendlyName != "" {
				attrs[strings.ToLower(attr.FriendlyName)] = strings.TrimSpace(attr.Values[0].Value)
			}
		}
	}
	for _, key := range []string{
		"email",
		"mail",
		"emailaddress",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress",
		"urn:oid:0.9.2342.19200300.100.1.3",
	} {
		if v := attrs[key]; v != "" && strings.Contains(v, "@") {
			email = strings.ToLower(v)
			break
		}
	}
	// Only when the provider says that it is an email. A user name can look like one, and people choose it (#660).
	if email == "" && assertion.Subject != nil && assertion.Subject.NameID != nil &&
		assertion.Subject.NameID.Format == string(saml.EmailAddressNameIDFormat) {
		nid := strings.TrimSpace(assertion.Subject.NameID.Value)
		if strings.Contains(nid, "@") {
			email = strings.ToLower(nid)
		}
	}
	if email == "" {
		return "", "", fmt.Errorf("saml assertion did not include an email")
	}
	for _, key := range []string{
		"displayname", "cn", "name",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name",
		"http://schemas.microsoft.com/identity/claims/displayname",
	} {
		if v := attrs[key]; v != "" {
			name = v
			break
		}
	}
	if name == "" {
		given := attrs["givenname"]
		if given == "" {
			given = attrs["http://schemas.xmlsoap.org/ws/2005/05/identity/claims/givenname"]
		}
		family := attrs["surname"]
		if family == "" {
			family = attrs["sn"]
		}
		if family == "" {
			family = attrs["http://schemas.xmlsoap.org/ws/2005/05/identity/claims/surname"]
		}
		name = strings.TrimSpace(given + " " + family)
	}
	return email, name, nil
}
