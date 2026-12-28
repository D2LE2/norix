package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrWebhookNotFound means that the webhook does not exist, was revoked, or is of another tenant.
var ErrWebhookNotFound = errors.New("webhook not found")

// WebhookToken is the push webhook of an application.
type WebhookToken struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"-"`
	WorkloadID     string     `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	// Legacy webhooks signed with the token of their address, so whoever saw it could start builds.
	// They are refused since 1.0.0, and stay in the list so that the panel can say it (#678).
	Legacy bool   `json:"legacy"`
	Secret string `json:"-"`
}

func CreateWebhookToken(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, tokenHash, secret string, actor AuditActor) error {
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return err
	}
	ciphertext, nonce, err := secrets.Encrypt(key, []byte(secret))
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO webhook_tokens (organization_id, workload_id, token_hash, secret_ciphertext, secret_nonce)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5) RETURNING id::text`,
		tenantID, workloadID, tokenHash, ciphertext, nonce).Scan(&id); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, tenantID, "webhook.created", "webhook", id, actor, map[string]string{"workload_id": workloadID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// FindWebhookToken uses the system pool: the request has no session.
func FindWebhookToken(ctx context.Context, pool *pgxpool.Pool, tokenHash string) (WebhookToken, error) {
	var item WebhookToken
	var ciphertext, nonce []byte
	err := pool.QueryRow(ctx, `
		SELECT id::text, organization_id::text, workload_id::text, secret_ciphertext, secret_nonce
		FROM webhook_tokens WHERE token_hash = $1`, tokenHash).
		Scan(&item.ID, &item.OrganizationID, &item.WorkloadID, &ciphertext, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebhookToken{}, ErrWebhookNotFound
	}
	if err != nil {
		return WebhookToken{}, err
	}
	if len(ciphertext) == 0 {
		item.Legacy = true
		return item, nil
	}
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return WebhookToken{}, err
	}
	secret, err := secrets.Decrypt(key, ciphertext, nonce)
	if err != nil {
		return WebhookToken{}, fmt.Errorf("decrypt webhook secret: %w", err)
	}
	item.Secret = string(secret)
	return item, nil
}

func ListWebhookTokens(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) ([]WebhookToken, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, organization_id::text, workload_id::text, created_at, last_used_at, secret_ciphertext IS NULL, ''
		FROM webhook_tokens WHERE workload_id = $1::uuid ORDER BY created_at DESC`, workloadID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[WebhookToken])
}

// RevokeWebhookToken deletes the webhook: its next delivery gets a 401.
func RevokeWebhookToken(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID, id string, actor AuditActor) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM webhook_tokens WHERE id::text = $1 AND workload_id::text = $2`, id, workloadID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrWebhookNotFound
	}
	if err := writeAudit(ctx, tx, tenantID, "webhook.revoked", "webhook", id, actor, map[string]string{"workload_id": workloadID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// TouchWebhookToken helps to find the webhooks that nobody uses.
func TouchWebhookToken(ctx context.Context, pool *pgxpool.Pool, item WebhookToken) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, item.OrganizationID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE webhook_tokens SET last_used_at = NOW() WHERE id = $1::uuid`, item.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
