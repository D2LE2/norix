package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitprovider"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrGitConnectionNotFound = errors.New("this account is no longer connected")
	ErrGitState              = errors.New("this link is not valid any more: start again from Repositories")
	ErrGitConnected          = errors.New("this account of GitHub is already connected: choose its repositories, or disconnect it first")
	ErrGitPreviewTaken       = errors.New("another app already makes the previews of this repository")
)

// GitConnection is an account of GitHub, GitLab or Gitea (#327). Its secrets never leave the control plane.
type GitConnection struct {
	ID        string    `json:"id"`
	Provider  string    `json:"provider"`
	Address   string    `json:"address"`
	Account   string    `json:"account"`
	CreatedAt time.Time `json:"created_at"`
	// Ready: the person has chosen the repositories in GitHub.
	Ready bool `json:"ready"`
	// ChooseURL is where the repositories are chosen in GitHub.
	ChooseURL string `json:"choose_url"`

	TenantID      string          `json:"-"`
	App           gitprovider.App `json:"-"`
	Key           string          `json:"-"`
	WebhookSecret string          `json:"-"`
}

// Server is for what the panel reads and changes. For the comments in GitHub, see App.Write.
func (c GitConnection) Server() (*gitprovider.Server, error) {
	if c.Provider == gitprovider.GitHub {
		return c.App.Read(), nil
	}
	return gitprovider.New(c.Provider, c.Address, c.Key)
}

const gitConnectionColumns = `id::text, organization_id::text, provider, address, account, app_id, app_slug, installation_id,
	secret_ciphertext, secret_nonce, webhook_ciphertext, webhook_nonce, created_at`

func scanGitConnection(row pgx.CollectableRow) (c GitConnection, err error) {
	var secret, secretNonce, webhook, webhookNonce []byte
	if err = row.Scan(&c.ID, &c.TenantID, &c.Provider, &c.Address, &c.Account, &c.App.ID, &c.App.Slug, &c.App.InstallationID,
		&secret, &secretNonce, &webhook, &webhookNonce, &c.CreatedAt); err != nil {
		return c, err
	}
	if c.Key, err = openVariableValue(secret, secretNonce); err != nil {
		return c, err
	}
	if c.WebhookSecret, err = openVariableValue(webhook, webhookNonce); err != nil {
		return c, err
	}
	c.Ready = c.Provider != gitprovider.GitHub || c.App.InstallationID != 0
	if c.Provider == gitprovider.GitHub {
		c.App.PrivateKey = c.Key
		c.ChooseURL = c.Address + "/apps/" + c.App.Slug + "/installations/new"
	}
	return c, nil
}

func ListGitConnections(ctx context.Context, pool *pgxpool.Pool, tenantID string) (list []GitConnection, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+gitConnectionColumns+` FROM git_connections ORDER BY created_at`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanGitConnection)
		return err
	})
	return list, err
}

func getGitConnection(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id string) (GitConnection, error) {
	rows, err := q.Query(ctx, `SELECT `+gitConnectionColumns+` FROM git_connections WHERE id::text = $1`, id)
	if err != nil {
		return GitConnection{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, scanGitConnection)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrGitConnectionNotFound
	}
	return found, err
}

func GetGitConnection(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (found GitConnection, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = getGitConnection(ctx, tx, id)
		return err
	})
	return found, err
}

// FindGitConnection uses the system pool: a webhook has no session.
func FindGitConnection(ctx context.Context, systemPool *pgxpool.Pool, id string) (GitConnection, error) {
	return getGitConnection(ctx, systemPool, id)
}

// SaveGitConnection adds an account, or changes the key of one that is already there: its apps stay.
func SaveGitConnection(ctx context.Context, pool *pgxpool.Pool, tenantID string, c GitConnection, actor AuditActor) (saved GitConnection, err error) {
	secret, secretNonce, err := sealVariableValue(c.Key)
	if err != nil {
		return saved, err
	}
	webhook, webhookNonce, err := sealVariableValue(c.WebhookSecret)
	if err != nil {
		return saved, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO git_connections (id, organization_id, provider, address, account, app_id, app_slug,
				secret_ciphertext, secret_nonce, webhook_ciphertext, webhook_nonce)
			VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			ON CONFLICT (organization_id, provider, address, account) DO UPDATE SET secret_ciphertext = $8, secret_nonce = $9
			WHERE EXCLUDED.app_id = 0
			RETURNING id::text`,
			c.ID, tenantID, c.Provider, c.Address, c.Account, c.App.ID, c.App.Slug, secret, secretNonce, webhook, webhookNonce).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGitConnected
		}
		if err != nil {
			return err
		}
		if saved, err = getGitConnection(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "git_connection.saved", "git_connection", id, actor, map[string]string{
			"provider": c.Provider, "address": c.Address, "account": c.Account,
		})
	})
	return saved, err
}

// SetGitInstallation keeps which installation of the GitHub App is the one of the person. 0: they removed it.
func SetGitInstallation(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, installationID int64) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE git_connections SET installation_id = $2 WHERE id = $1::uuid`, id, installationID)
		return err
	})
}

// DeleteGitConnection forgets an account and its keys. The apps stay as they are, and nothing deploys them alone.
func DeleteGitConnection(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var provider, account string
		err := tx.QueryRow(ctx, `DELETE FROM git_connections WHERE id::text = $1 RETURNING provider, account`, id).Scan(&provider, &account)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGitConnectionNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "git_connection.deleted", "git_connection", id, actor, map[string]string{"provider": provider, "account": account})
	})
}

// NewGitState is for a person who goes to GitHub: only they can come back with it, once, in one hour.
func NewGitState(ctx context.Context, pool *pgxpool.Pool, tenantID, userID string) (state, connectionID string, err error) {
	state = rand.Text()
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM git_connection_states WHERE expires_at < NOW()`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO git_connection_states (state_hash, organization_id, user_id, connection_id, expires_at)
			VALUES ($1, $2::uuid, $3::uuid, gen_random_uuid(), NOW() + INTERVAL '1 hour') RETURNING connection_id::text`,
			gitStateHash(state), tenantID, userID).Scan(&connectionID)
	})
	return state, connectionID, err
}

func UseGitState(ctx context.Context, pool *pgxpool.Pool, tenantID, userID, state string) (connectionID string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			DELETE FROM git_connection_states WHERE state_hash = $1 AND user_id = $2::uuid AND expires_at > NOW()
			RETURNING connection_id::text`, gitStateHash(state), userID).Scan(&connectionID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrGitState
	}
	return connectionID, err
}

func gitStateHash(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// GitRepository is one that has an app.
type GitRepository struct {
	ID       int64
	Name     string
	CloneURL string
	KeyID    int64
}

func ListGitRepositories(ctx context.Context, pool *pgxpool.Pool, tenantID, connectionID string) (list []GitRepository, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT repository_id, name, clone_url, key_id FROM git_repositories WHERE connection_id::text = $1`, connectionID)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[GitRepository])
		return err
	})
	return list, err
}

// SaveGitRepository keeps a repository, with the private part of its key and its server if it has one.
func SaveGitRepository(ctx context.Context, pool *pgxpool.Pool, tenantID, connectionID string, r GitRepository, privateKey, knownHost string) error {
	var key, nonce []byte
	if privateKey != "" {
		var err error
		if key, nonce, err = sealVariableValue(privateKey); err != nil {
			return err
		}
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO git_repositories (connection_id, repository_id, organization_id, name, clone_url, key_id, key_ciphertext, key_nonce, known_host)
			VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (connection_id, repository_id) DO UPDATE SET name = $4, clone_url = $5, key_id = $6, key_ciphertext = $7, key_nonce = $8, known_host = $9`,
			connectionID, r.ID, tenantID, r.Name, r.CloneURL, r.KeyID, key, nonce, knownHost)
		return err
	})
}

// GitLink says where the code of an app comes from.
type GitLink struct {
	WorkloadID    string `json:"-"`
	ConnectionID  string `json:"connection_id"`
	Provider      string `json:"provider"`
	Account       string `json:"account"`
	RepositoryID  int64  `json:"repository_id"`
	Repository    string `json:"repository"`
	OnPush        bool   `json:"on_push"`
	OnPullRequest bool   `json:"on_pull_request"`
}

// A link is only for the address that it gave to the app: with another one, the app is like any other.
const gitLinkSQL = `
	SELECT l.workload_id::text, l.connection_id::text, c.provider, c.account, l.repository_id, r.name, l.on_push, l.on_pull_request
	FROM git_links l JOIN git_repositories r USING (connection_id, repository_id) JOIN git_connections c ON c.id = l.connection_id
	JOIN workloads w ON w.id = l.workload_id AND w.git_url = r.clone_url AND w.status <> 'deleting'`

// GetGitLink returns nil for an app without one.
func GetGitLink(ctx context.Context, pool *pgxpool.Pool, tenantID, workloadID string) (link *GitLink, err error) {
	links, err := queryGitLinks(ctx, pool, tenantID, ` WHERE l.workload_id::text = $1`, workloadID)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	return &links[0], nil
}

// GitLinksOf returns the apps of a repository.
func GitLinksOf(ctx context.Context, pool *pgxpool.Pool, tenantID, connectionID string, repositoryID int64) ([]GitLink, error) {
	return queryGitLinks(ctx, pool, tenantID, ` WHERE l.connection_id::text = $1 AND l.repository_id = $2`, connectionID, repositoryID)
}

func queryGitLinks(ctx context.Context, pool *pgxpool.Pool, tenantID, where string, args ...any) (links []GitLink, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, gitLinkSQL+where, args...)
		if err != nil {
			return err
		}
		links, err = pgx.CollectRows(rows, pgx.RowToStructByPos[GitLink])
		return err
	})
	return links, err
}

// SaveGitLink connects an app with a repository of SaveGitRepository, and gives it its address.
func SaveGitLink(ctx context.Context, pool *pgxpool.Pool, tenantID string, link GitLink, actor AuditActor) error {
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := lockLiveWorkload(ctx, tx, link.WorkloadID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO git_links (workload_id, organization_id, connection_id, repository_id, on_push, on_pull_request)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)
			ON CONFLICT (workload_id) DO UPDATE SET connection_id = $3::uuid, repository_id = $4, on_push = $5, on_pull_request = $6`,
			link.WorkloadID, tenantID, link.ConnectionID, link.RepositoryID, link.OnPush, link.OnPullRequest); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE workloads w SET git_url = r.clone_url, source_kind = 'git', updated_at = NOW()
			FROM git_repositories r WHERE w.id = $1::uuid AND r.connection_id = $2::uuid AND r.repository_id = $3 AND w.git_url <> r.clone_url`,
			link.WorkloadID, link.ConnectionID, link.RepositoryID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "workload.git_link", "workload", link.WorkloadID, actor, map[string]string{"connection_id": link.ConnectionID})
	})
	if err != nil && strings.Contains(err.Error(), "git_links_previews") {
		return ErrGitPreviewTaken
	}
	return err
}

// gitRepositoryKey is the key of the repository of an app and the identity of its server, for the node that clones it.
func gitRepositoryKey(ctx context.Context, tx pgx.Tx, workloadID string) (private, knownHost string, err error) {
	var key, nonce []byte
	err = tx.QueryRow(ctx, `
		SELECT r.key_ciphertext, r.key_nonce, r.known_host FROM git_links l JOIN git_repositories r USING (connection_id, repository_id)
		JOIN workloads w ON w.id = l.workload_id AND w.git_url = r.clone_url
		WHERE l.workload_id = $1::uuid AND r.key_ciphertext IS NOT NULL`, workloadID).Scan(&key, &nonce, &knownHost)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	private, err = openVariableValue(key, nonce)
	return private, knownHost, err
}

// GitHubOfBuild returns the App and the repository of a build that a node is making. ErrGitConnectionNotFound
// when the build is of another node, has ended, or does not come from GitHub.
func GitHubOfBuild(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID, buildID string) (app gitprovider.App, repositoryID int64, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var id string
		err := tx.QueryRow(ctx, `
			SELECT l.connection_id::text, l.repository_id FROM builds b JOIN git_links l ON l.workload_id = b.workload_id
			JOIN git_repositories r USING (connection_id, repository_id) JOIN git_connections c ON c.id = l.connection_id
			WHERE b.id::text = $1 AND b.assigned_node_id = $2::uuid AND b.status IN ('building', 'queued') AND b.git_url = r.clone_url AND c.provider = 'github'`,
			buildID, nodeID).Scan(&id, &repositoryID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGitConnectionNotFound
		}
		if err != nil {
			return err
		}
		connection, err := getGitConnection(ctx, tx, id)
		app = connection.App
		return err
	})
	return app, repositoryID, err
}

// GitPreviewsOn says if an app of a connected account makes previews.
func GitPreviewsOn(ctx context.Context, pool *pgxpool.Pool, tenantID string) (on bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM git_links WHERE on_pull_request)`).Scan(&on)
	})
	return on, err
}
