// Package samlauth implements SAML 2.0 SP login against stored IdP metadata (#55).
package samlauth

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

const (
	MetaIDPMetadataXML = "idp_metadata_xml"
	MetaIDPMetadataURL = "idp_metadata_url"
	MetaIDPEntityID    = "idp_entity_id"
	MetaIDPSSOURL      = "idp_sso_url"
)

// ImportedIdP is the normalized result of parsing IdP metadata.
type ImportedIdP struct {
	EntityID    string
	SSOURL      string
	MetadataXML string
	Descriptor  *saml.EntityDescriptor
}

// ParseIdPMetadata parses IdP EntityDescriptor XML (Keycloak, TestShib, Okta, …).
func ParseIdPMetadata(raw []byte) (ImportedIdP, error) {
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 {
		return ImportedIdP{}, fmt.Errorf("idp metadata xml is required")
	}
	desc, err := samlsp.ParseMetadata(raw)
	if err != nil {
		return ImportedIdP{}, fmt.Errorf("parse idp metadata: %w", err)
	}
	if desc.EntityID == "" {
		return ImportedIdP{}, fmt.Errorf("idp metadata missing entityID")
	}
	sso := firstSSOLocation(desc)
	if sso == "" {
		return ImportedIdP{}, fmt.Errorf("idp metadata has no SingleSignOnService")
	}
	return ImportedIdP{
		EntityID:    desc.EntityID,
		SSOURL:      sso,
		MetadataXML: string(raw),
		Descriptor:  desc,
	}, nil
}

func firstSSOLocation(desc *saml.EntityDescriptor) string {
	for _, idp := range desc.IDPSSODescriptors {
		for _, svc := range idp.SingleSignOnServices {
			if svc.Location != "" && (svc.Binding == saml.HTTPRedirectBinding || svc.Binding == saml.HTTPPostBinding) {
				return svc.Location
			}
		}
		for _, svc := range idp.SingleSignOnServices {
			if svc.Location != "" {
				return svc.Location
			}
		}
	}
	return ""
}

// FetchIdPMetadata downloads metadata from an https/http URL after SSRF checks.
func FetchIdPMetadata(ctx context.Context, rawURL string) (ImportedIdP, error) {
	rawURL = strings.TrimSpace(rawURL)
	if err := gitssrf.PolicyFromEnv().ValidateWebhookURL(rawURL); err != nil {
		return ImportedIdP{}, fmt.Errorf("idp metadata url rejected: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ImportedIdP{}, err
	}
	req.Header.Set("Accept", "application/samlmetadata+xml, application/xml, text/xml, */*")
	client := gitssrf.PolicyFromEnv().HTTPClient(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return ImportedIdP{}, fmt.Errorf("fetch idp metadata: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ImportedIdP{}, fmt.Errorf("fetch idp metadata: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return ImportedIdP{}, fmt.Errorf("read idp metadata: %w", err)
	}
	imported, err := ParseIdPMetadata(body)
	if err != nil {
		return ImportedIdP{}, err
	}
	return imported, nil
}

// ImportFromProviderFields resolves paste XML and/or metadata URL into ImportedIdP.
// Prefer explicit XML; else fetch issuer_url / metadata URL when it looks like http(s).
func ImportFromProviderFields(ctx context.Context, issuerURL string, metadata map[string]string) (ImportedIdP, error) {
	if metadata == nil {
		metadata = map[string]string{}
	}
	if xml := strings.TrimSpace(metadata[MetaIDPMetadataXML]); xml != "" {
		return ParseIdPMetadata([]byte(xml))
	}
	candidates := []string{
		strings.TrimSpace(metadata[MetaIDPMetadataURL]),
		strings.TrimSpace(issuerURL),
	}
	for _, candidate := range candidates {
		if candidate == "" || strings.HasPrefix(candidate, "stub://") {
			continue
		}
		if u, err := url.Parse(candidate); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			return FetchIdPMetadata(ctx, candidate)
		}
	}
	return ImportedIdP{}, fmt.Errorf("saml provider requires idp_metadata_xml or an http(s) metadata URL")
}

// ApplyImport writes normalized fields into a metadata map and returns issuer (= entity ID).
func ApplyImport(imported ImportedIdP, metadata map[string]string) (issuerURL string, out map[string]string) {
	out = map[string]string{}
	for k, v := range metadata {
		out[k] = v
	}
	out[MetaIDPMetadataXML] = imported.MetadataXML
	out[MetaIDPEntityID] = imported.EntityID
	out[MetaIDPSSOURL] = imported.SSOURL
	return imported.EntityID, out
}
