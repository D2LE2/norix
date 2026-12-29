package db

import (
	"context"
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/ssh"
)

var ErrDeployKeyNotFound = errors.New("deploy key not found")

// DeployKeyOwner is what a deploy key belongs to: its table and the column of deploy_keys.
type DeployKeyOwner struct{ table, column string }

var (
	AppDeployKey     = DeployKeyOwner{"workloads", "workload_id"}
	ComposeDeployKey = DeployKeyOwner{"compose_stacks", "stack_id"}
)

// DeployKey has no private part: nothing outside of this file and of the node that clones needs it.
type DeployKey struct {
	PublicKey string    `json:"public_key"`
	CreatedAt time.Time `json:"created_at"`
}

// NewSSHKey returns the line for authorized_keys, and the private part.
func NewSSHKey() (public, private string, err error) {
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		return "", "", err
	}
	sshPublic, err := ssh.NewPublicKey(publicKey)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(privateKey, "")
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublic))), string(pem.EncodeToMemory(block)), nil
}

// CreateDeployKey makes a new key, which replaces the one before.
func CreateDeployKey(ctx context.Context, pool *pgxpool.Pool, tenantID string, owner DeployKeyOwner, id string, actor AuditActor) (key DeployKey, err error) {
	public, private, err := NewSSHKey()
	if err != nil {
		return key, err
	}
	encrypted, nonce, err := sealVariableValue(private)
	if err != nil {
		return key, fmt.Errorf("encrypt deploy key: %w", err)
	}
	key.PublicKey = public + " norix-" + id
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The foreign key does not see the organization. The id comes from an address, so it may be anything.
		var found bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+owner.table+` WHERE id::text = $1)`, id).Scan(&found); err != nil {
			return err
		}
		if !found {
			return ErrDeployKeyNotFound
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO deploy_keys (organization_id, `+owner.column+`, public_key, private_key_enc, private_key_nonce)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)
			ON CONFLICT (`+owner.column+`) DO UPDATE SET public_key = EXCLUDED.public_key,
				private_key_enc = EXCLUDED.private_key_enc, private_key_nonce = EXCLUDED.private_key_nonce, created_at = NOW()
			RETURNING created_at`, tenantID, id, key.PublicKey, encrypted, nonce).Scan(&key.CreatedAt); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "deploy_key.created", "deploy_key", id, actor, map[string]string{"public_key": key.PublicKey})
	})
	return key, err
}

func GetDeployKey(ctx context.Context, pool *pgxpool.Pool, tenantID string, owner DeployKeyOwner, id string) (key DeployKey, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT public_key, created_at FROM deploy_keys WHERE `+owner.column+`::text = $1`, id).Scan(&key.PublicKey, &key.CreatedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrDeployKeyNotFound
	}
	return key, err
}

func DeleteDeployKey(ctx context.Context, pool *pgxpool.Pool, tenantID string, owner DeployKeyOwner, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM deploy_keys WHERE `+owner.column+`::text = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrDeployKeyNotFound
		}
		return writeAudit(ctx, tx, tenantID, "deploy_key.deleted", "deploy_key", id, actor, nil)
	})
}

// deployPrivateKey is only for the node that clones. It returns "" without a key, and for an address
// that does not use SSH.
func deployPrivateKey(ctx context.Context, tx pgx.Tx, owner DeployKeyOwner, id, gitURL string) (string, error) {
	if strings.HasPrefix(strings.ToLower(gitURL), "https://") {
		return "", nil
	}
	var encrypted, nonce []byte
	err := tx.QueryRow(ctx, `SELECT private_key_enc, private_key_nonce FROM deploy_keys WHERE `+owner.column+` = $1::uuid`, id).Scan(&encrypted, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	private, err := openVariableValue(encrypted, nonce)
	if err != nil {
		return "", fmt.Errorf("decrypt deploy key: %w", err)
	}
	return private, nil
}
