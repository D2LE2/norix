package db

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/samlauth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SSOPasswordPlaceholder marks users provisioned via SSO (password login disabled).
const SSOPasswordPlaceholder = "$sso$no-password"

type SSOProvider struct {
	ID             string
	OrganizationID string
	Name           string
	Kind           string
	IssuerURL      string
	ClientID       string
	ClientSecret   string // Only GetSSOProviderByID fills it.
	Enabled        bool
	Metadata       map[string]string
}

func ListSSOProviders(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]SSOProvider, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin list sso: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, organization_id::text, name, kind, issuer_url, client_id, enabled, metadata::text
		FROM sso_providers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list sso providers: %w", err)
	}
	defer rows.Close()
	out := make([]SSOProvider, 0)
	for rows.Next() {
		var item SSOProvider
		var meta string
		if err := rows.Scan(&item.ID, &item.OrganizationID, &item.Name, &item.Kind, &item.IssuerURL, &item.ClientID, &item.Enabled, &meta); err != nil {
			return nil, fmt.Errorf("scan sso: %w", err)
		}
		item.Metadata = map[string]string{}
		_ = json.Unmarshal([]byte(meta), &item.Metadata)
		out = append(out, item)
	}
	return out, rows.Err()
}

// ssoProviderMetadata returns "" when the provider does not exist yet.
func ssoProviderMetadata(ctx context.Context, pool *pgxpool.Pool, organizationID, name string) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin read sso metadata: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return "", err
	}
	var metadata string
	err = tx.QueryRow(ctx, `
		SELECT metadata::text FROM sso_providers
		WHERE organization_id = $1::uuid AND name = $2`, organizationID, name).Scan(&metadata)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("read sso metadata: %w", err)
	}
	return metadata, nil
}

func UpsertSSOProvider(ctx context.Context, pool *pgxpool.Pool, organizationID string, provider SSOProvider, clientSecret string, actor AuditActor) (SSOProvider, error) {
	name := strings.TrimSpace(provider.Name)
	kind := strings.TrimSpace(strings.ToLower(provider.Kind))
	if name == "" {
		return SSOProvider{}, fmt.Errorf("provider name is required")
	}
	if kind != "oidc" && kind != "saml" {
		return SSOProvider{}, fmt.Errorf("provider kind must be oidc or saml")
	}
	metadata := map[string]string{}
	for k, v := range provider.Metadata {
		metadata[k] = v
	}
	if kind == "saml" {
		if strings.TrimSpace(metadata[samlauth.MetaIDPMetadataXML]) == "" {
			existingMeta, err := ssoProviderMetadata(ctx, pool, organizationID, name)
			if err != nil {
				return SSOProvider{}, err
			}
			var prev map[string]string
			if existingMeta != "" {
				_ = json.Unmarshal([]byte(existingMeta), &prev)
			}
			if xml := strings.TrimSpace(prev[samlauth.MetaIDPMetadataXML]); xml != "" {
				metadata[samlauth.MetaIDPMetadataXML] = xml
			}
		}
		imported, err := samlauth.ImportFromProviderFields(ctx, provider.IssuerURL, metadata)
		if err != nil {
			return SSOProvider{}, err
		}
		provider.IssuerURL, metadata = samlauth.ApplyImport(imported, metadata)
	}
	meta := []byte(`{}`)
	if len(metadata) > 0 {
		encoded, err := json.Marshal(metadata)
		if err != nil {
			return SSOProvider{}, fmt.Errorf("encode sso metadata: %w", err)
		}
		meta = encoded
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return SSOProvider{}, fmt.Errorf("begin upsert sso: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return SSOProvider{}, err
	}

	secretEnc, secretNonce, err := sealSSOSecret(clientSecret)
	if err != nil {
		return SSOProvider{}, err
	}
	var stored SSOProvider
	query := `
		INSERT INTO sso_providers (organization_id, name, kind, issuer_url, client_id, client_secret_enc, client_secret_nonce, metadata, enabled)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
		ON CONFLICT (organization_id, name) DO UPDATE SET
			kind = EXCLUDED.kind,
			issuer_url = EXCLUDED.issuer_url,
			client_id = EXCLUDED.client_id,
			client_secret_enc = CASE WHEN $6 <> '' THEN EXCLUDED.client_secret_enc ELSE sso_providers.client_secret_enc END,
			client_secret_nonce = CASE WHEN $6 <> '' THEN EXCLUDED.client_secret_nonce ELSE sso_providers.client_secret_nonce END,
			metadata = EXCLUDED.metadata,
			enabled = EXCLUDED.enabled,
			updated_at = NOW()
		RETURNING id::text, organization_id::text, name, kind, issuer_url, client_id, enabled, metadata::text`
	err = tx.QueryRow(ctx, query,
		organizationID, name, kind, provider.IssuerURL, provider.ClientID, secretEnc, secretNonce, meta, provider.Enabled,
	).Scan(&stored.ID, &stored.OrganizationID, &stored.Name, &stored.Kind, &stored.IssuerURL, &stored.ClientID, &stored.Enabled, &meta)
	if err != nil {
		return SSOProvider{}, fmt.Errorf("upsert sso provider: %w", err)
	}
	stored.Metadata = map[string]string{}
	_ = json.Unmarshal(meta, &stored.Metadata)
	// Never return full IdP XML on list/upsert responses (size + cert material).
	delete(stored.Metadata, samlauth.MetaIDPMetadataXML)
	if err := writeAudit(ctx, tx, organizationID, "sso_provider.changed", "sso_provider", stored.ID, actor, map[string]string{
		"name": stored.Name, "kind": stored.Kind, "issuer": stored.IssuerURL, "enabled": fmt.Sprint(stored.Enabled),
	}); err != nil {
		return SSOProvider{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SSOProvider{}, fmt.Errorf("commit sso: %w", err)
	}
	return stored, nil
}

// GetSSOProviderByID loads a provider (including client secret) by id.
// Intended for bootstrap/migration pool (bypasses RLS) during OIDC login.
func GetSSOProviderByID(ctx context.Context, pool *pgxpool.Pool, providerID string) (SSOProvider, error) {
	var item SSOProvider
	var meta, secretEnc string
	var secretNonce []byte
	err := pool.QueryRow(ctx, `
		SELECT id::text, organization_id::text, name, kind, issuer_url, client_id,
		       client_secret_enc, client_secret_nonce, enabled, metadata::text
		FROM sso_providers WHERE id = $1::uuid`, providerID).Scan(
		&item.ID, &item.OrganizationID, &item.Name, &item.Kind, &item.IssuerURL,
		&item.ClientID, &secretEnc, &secretNonce, &item.Enabled, &meta,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return SSOProvider{}, fmt.Errorf("sso provider not found")
		}
		return SSOProvider{}, fmt.Errorf("get sso provider: %w", err)
	}
	item.Metadata = map[string]string{}
	_ = json.Unmarshal([]byte(meta), &item.Metadata)
	if item.ClientSecret, err = openSSOSecret(secretEnc, secretNonce); err != nil {
		return SSOProvider{}, fmt.Errorf("read the client secret of the sso provider: %w", err)
	}
	return item, nil
}

func sealSSOSecret(plain string) (encoded string, nonce []byte, err error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", nil, nil
	}
	ciphertext, nonce, err := sealVariableValue(plain)
	if err != nil {
		return "", nil, fmt.Errorf("encrypt sso client secret: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nonce, nil
}

// openSSOSecret also reads the rows without a nonce: before migration 56 the secret was plain text.
func openSSOSecret(stored string, nonce []byte) (string, error) {
	if len(nonce) == 0 {
		return strings.TrimSpace(stored), nil
	}
	ciphertext, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return "", err
	}
	return openVariableValue(ciphertext, nonce)
}

// BackfillEncryptSSOSecrets encrypts the client secrets that an older version saved as plain text (#641).
func BackfillEncryptSSOSecrets(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	rows, err := pool.Query(ctx, `
		SELECT id::text, client_secret_enc FROM sso_providers
		WHERE client_secret_nonce IS NULL AND btrim(client_secret_enc) <> ''`)
	if err != nil {
		return 0, err
	}
	pending, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Secret string }])
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, row := range pending {
		encoded, nonce, err := sealSSOSecret(row.Secret)
		if err != nil {
			return updated, err
		}
		// Another replica, or a person, can change the row at the same time.
		tag, err := pool.Exec(ctx, `
			UPDATE sso_providers SET client_secret_enc = $2, client_secret_nonce = $3
			WHERE id = $1::uuid AND client_secret_nonce IS NULL AND client_secret_enc = $4`, row.ID, encoded, nonce, row.Secret)
		if err != nil {
			return updated, err
		}
		updated += int(tag.RowsAffected())
	}
	return updated, nil
}

// ListEnabledOIDCProviders returns public fields for login UI (no secrets).
func ListEnabledOIDCProviders(ctx context.Context, pool *pgxpool.Pool) ([]SSOProvider, error) {
	return listEnabledSSOProvidersByKind(ctx, pool, "oidc")
}

// ListEnabledSAMLProviders returns public fields for login UI (no secrets / no XML).
func ListEnabledSAMLProviders(ctx context.Context, pool *pgxpool.Pool) ([]SSOProvider, error) {
	return listEnabledSSOProvidersByKind(ctx, pool, "saml")
}

func listEnabledSSOProvidersByKind(ctx context.Context, pool *pgxpool.Pool, kind string) ([]SSOProvider, error) {
	rows, err := pool.Query(ctx, `
		SELECT id::text, organization_id::text, name, kind, issuer_url, client_id, enabled
		FROM sso_providers
		WHERE enabled = TRUE AND kind = $1
		ORDER BY name`, kind)
	if err != nil {
		return nil, fmt.Errorf("list enabled %s providers: %w", kind, err)
	}
	defer rows.Close()
	out := make([]SSOProvider, 0)
	for rows.Next() {
		var item SSOProvider
		if err := rows.Scan(&item.ID, &item.OrganizationID, &item.Name, &item.Kind, &item.IssuerURL, &item.ClientID, &item.Enabled); err != nil {
			return nil, fmt.Errorf("scan %s provider: %w", kind, err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// FindOrCreateSSOUser finds a user in the organization by email or JIT-provisions a member.
func FindOrCreateSSOUser(ctx context.Context, pool *pgxpool.Pool, organizationID, email, name string) (AuthUser, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	name = strings.TrimSpace(name)
	if organizationID == "" || email == "" {
		return AuthUser{}, fmt.Errorf("organization and email are required")
	}
	if name == "" {
		name = email
	}
	user, err := FindUser(ctx, pool, organizationID, email)
	if err == nil {
		return user, nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return AuthUser{}, fmt.Errorf("begin sso user: %w", err)
	}
	defer tx.Rollback(ctx)
	var userID string
	err = tx.QueryRow(ctx, `
		INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
		VALUES ($1::uuid, $2, $2, $3, 'member', $4)
		ON CONFLICT (organization_id, email_normalized) DO UPDATE SET
			name = CASE WHEN EXCLUDED.name <> '' THEN EXCLUDED.name ELSE users.name END,
			updated_at = NOW()
		RETURNING id::text`,
		organizationID, email, name, SSOPasswordPlaceholder).Scan(&userID)
	if err != nil {
		return AuthUser{}, fmt.Errorf("create sso user: %w", err)
	}
	if err := joinDefaultTeam(ctx, tx, organizationID, userID, "member"); err != nil {
		return AuthUser{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AuthUser{}, fmt.Errorf("commit sso user: %w", err)
	}
	return FindUser(ctx, pool, organizationID, email)
}
