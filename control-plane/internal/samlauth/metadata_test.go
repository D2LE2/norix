package samlauth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/crewjam/saml"
)

func TestParseIdPMetadataTwoIdPs(t *testing.T) {
	cases := []struct {
		file     string
		entityID string
		wantSSO  bool
	}{
		{"testdata/testshib_idp_metadata.xml", "https://idp.testshib.org/idp/shibboleth", true},
		{"testdata/keycloak_idp_metadata.xml", "http://localhost:8081/realms/norix", true},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Clean(tc.file))
			if err != nil {
				t.Fatal(err)
			}
			imported, err := ParseIdPMetadata(raw)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if imported.EntityID != tc.entityID {
				t.Fatalf("entityID=%q want %q", imported.EntityID, tc.entityID)
			}
			if tc.wantSSO && imported.SSOURL == "" {
				t.Fatal("expected SSO URL")
			}
			if imported.Descriptor == nil || len(imported.Descriptor.IDPSSODescriptors) == 0 {
				t.Fatal("missing IDPSSODescriptor")
			}
			issuer, meta := ApplyImport(imported, nil)
			if issuer != tc.entityID {
				t.Fatalf("issuer=%q", issuer)
			}
			if meta[MetaIDPEntityID] != tc.entityID || meta[MetaIDPMetadataXML] == "" {
				t.Fatalf("metadata map incomplete: %#v", meta)
			}
		})
	}
}

func TestParseIdPMetadataRejectsEmpty(t *testing.T) {
	if _, err := ParseIdPMetadata(nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestEmailAndNameFromAttributes(t *testing.T) {
	assertion := &saml.Assertion{
		AttributeStatements: []saml.AttributeStatement{{
			Attributes: []saml.Attribute{
				{Name: "email", Values: []saml.AttributeValue{{Value: "user@example.com"}}},
				{Name: "displayName", Values: []saml.AttributeValue{{Value: "Ada Lovelace"}}},
			},
		}},
	}
	email, name, err := EmailAndName(assertion)
	if err != nil {
		t.Fatal(err)
	}
	if email != "user@example.com" || name != "Ada Lovelace" {
		t.Fatalf("got %q %q", email, name)
	}
}

func TestEmailAndNameFromNameID(t *testing.T) {
	assertion := &saml.Assertion{
		Subject: &saml.Subject{NameID: &saml.NameID{Value: "jit@example.com", Format: string(saml.EmailAddressNameIDFormat)}},
	}
	email, _, err := EmailAndName(assertion)
	if err != nil {
		t.Fatal(err)
	}
	if email != "jit@example.com" {
		t.Fatalf("got %q", email)
	}
	// A name that only looks like an email can be the one of another person.
	for _, format := range []saml.NameIDFormat{"", saml.PersistentNameIDFormat, saml.UnspecifiedNameIDFormat} {
		assertion.Subject.NameID.Format = string(format)
		if email, _, err := EmailAndName(assertion); err == nil {
			t.Fatalf("%q was accepted as the email %s", format, email)
		}
	}
}
