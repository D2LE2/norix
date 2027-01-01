package db

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxUpload is the way of a copy from its node to the S3 of the organization (#427). The node encrypts it with
// a key that is only for this file, and gets addresses that are valid for one part of it.
type SandboxUpload struct {
	Key string // In base64.

	store    *backupStore
	file, id string
}

// sandboxStore is where the copies go: the same place as the backups.
func sandboxStore(ctx context.Context, tx pgx.Tx) (*backupStore, error) {
	store, err := currentStore(ctx, tx)
	if err != nil {
		return nil, SandboxProblemf(SandboxUnsupported, "%s", storeProblem(err))
	}
	if store == nil {
		return nil, SandboxProblemf(SandboxUnsupported, "there is no place outside of the nodes: choose one in Backups first")
	}
	return store, nil
}

// CheckSandboxStore is before the work of making a copy.
func CheckSandboxStore(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := sandboxStore(ctx, tx)
		return err
	})
}

func StartSandboxUpload(ctx context.Context, pool *pgxpool.Pool, tenantID, snapshotID string) (*SandboxUpload, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	up := &SandboxUpload{Key: base64.StdEncoding.EncodeToString(key)}
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) (err error) {
		up.store, err = sandboxStore(ctx, tx)
		return err
	}); err != nil {
		return nil, err
	}
	up.file = up.store.prefixFolder + "/sandboxes/" + snapshotID
	id, err := up.store.startUpload(ctx, up.file)
	if err != nil {
		return nil, SandboxProblemf(SandboxStart, "%v", up.store.explain("keep a copy", err))
	}
	up.id = id
	return up, nil
}

func (up *SandboxUpload) Part(number int32) (string, error) {
	if number < 1 || number > maxUploadParts {
		return "", errors.New("the copy is too large")
	}
	return up.store.presignPart(up.file, up.id, number)
}

func (up *SandboxUpload) Abort(ctx context.Context) { _ = up.store.abortUpload(ctx, up.file, up.id) }

// End joins the parts, and saves where the file is.
func (up *SandboxUpload) End(ctx context.Context, pool *pgxpool.Pool, tenantID, snapshotID string, etags []string, bytes int64) error {
	if err := up.store.finishUpload(ctx, up.file, up.id, etags); err != nil {
		return err
	}
	secret, nonce, err := sealVariableValue(up.Key)
	if err != nil {
		return err
	}
	gone := false
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sandbox_snapshots SET stored_key = $2, stored_in = NULLIF($3, '')::uuid, stored_bytes = $4, stored_secret = $5, stored_nonce = $6 WHERE id::text = $1`,
			snapshotID, up.file, up.store.id, bytes, secret, nonce)
		if err == nil && tag.RowsAffected() == 0 { // Somebody deleted the copy in the meantime.
			_, err = tx.Exec(ctx, `INSERT INTO sandbox_stored_gone (organization_id, stored_key, stored_in) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid)`, tenantID, up.file, up.store.id)
			gone = true
		}
		return err
	})
	if err == nil && gone {
		err = SandboxProblemf(SandboxNotFound, "somebody deleted the copy while it was sent")
	}
	return err
}

// SandboxTransferTime is the most for one copy that goes outside, or comes.
const SandboxTransferTime = 2 * time.Hour

// SandboxFetch is what a node needs to get a copy.
type SandboxFetch struct {
	NodeID    string
	NodeName  string
	URL, Key  string
	Container bool
}

// StartSandboxFetch chooses a node for a sandbox that starts from this copy, among the ones that do not have it, and
// that are not in `not`. Nil: there is none, or the copy is not outside.
func StartSandboxFetch(ctx context.Context, pool *pgxpool.Pool, tenantID string, sandbox Sandbox, connected, not []string) (fetch *SandboxFetch, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		from, err := oneSnapshot(ctx, tx, sandbox.SnapshotID)
		if err != nil || from.State != SnapshotReady {
			return err
		}
		var file, destination string
		var secret, nonce []byte
		if err := tx.QueryRow(ctx, `SELECT stored_key, COALESCE(stored_in::text, ''), stored_secret, stored_nonce FROM sandbox_snapshots WHERE id::text = $1`, from.ID).Scan(&file, &destination, &secret, &nonce); err != nil || file == "" {
			return err
		}
		have, err := nodesWithSnapshot(ctx, tx, from.ID)
		if err != nil {
			return err
		}
		nodes, err := sandboxNodes(ctx, tx, connected)
		if err != nil {
			return err
		}
		nodes = slices.DeleteFunc(nodes, func(node SandboxNode) bool { return slices.Contains(have, node.ID) || slices.Contains(not, node.ID) })
		node, _, err := ChooseSandboxNode(onlyTiersOf(nodes, from), sandbox, HostedMode())
		var problem *SandboxProblem
		if errors.As(err, &problem) {
			return nil
		}
		if err != nil {
			return err
		}
		store, err := storeOf(ctx, tx, destination)
		if err != nil {
			return SandboxProblemf(SandboxUnsupported, "%s", storeProblem(err))
		}
		found := &SandboxFetch{NodeID: node.ID, NodeName: node.Name, Container: from.Tier != SandboxTierMicroVM}
		if found.Key, err = openVariableValue(secret, nonce); err != nil {
			return errors.New("the key of the copy was saved with another key of the panel")
		}
		if found.URL, err = store.transfer("GET", file); err != nil {
			return err
		}
		// In the list of the node from now, or it would remove what it is getting.
		_, err = tx.Exec(ctx, `INSERT INTO sandbox_snapshot_nodes (organization_id, snapshot_id, node_id) VALUES ($1::uuid, $2::uuid, $3::uuid) ON CONFLICT DO NOTHING`, tenantID, from.ID, node.ID)
		fetch = found
		return err
	})
	return fetch, err
}

func EndSandboxFetch(ctx context.Context, pool *pgxpool.Pool, tenantID, snapshotID, nodeID string, ready bool) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// Another request for the same copy can have failed, and taken the row away.
		query := `INSERT INTO sandbox_snapshot_nodes (organization_id, snapshot_id, node_id, ready) SELECT c.organization_id, c.id, n.id, TRUE FROM sandbox_snapshots c, nodes n
			WHERE c.id::text = $1 AND n.id::text = $2 ON CONFLICT (snapshot_id, node_id) DO UPDATE SET ready = TRUE`
		if !ready {
			query = `DELETE FROM sandbox_snapshot_nodes WHERE NOT ready AND snapshot_id::text = $1 AND node_id::text = $2`
		}
		_, err := tx.Exec(ctx, query, snapshotID, nodeID)
		return err
	})
}

func nodesWithSnapshot(ctx context.Context, tx pgx.Tx, id string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT node_id::text FROM sandbox_snapshot_nodes WHERE snapshot_id::text = $1 AND ready`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// onlyTiersOf leaves in each node the isolations that can start this copy.
func onlyTiersOf(nodes []SandboxNode, from SandboxSnapshot) []SandboxNode {
	accepted := []string{from.Tier}
	if from.Tier == SandboxTierContainer {
		accepted = append(accepted, SandboxTierGVisor)
	}
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Tiers = slices.DeleteFunc(slices.Clone(out[i].Tiers), func(tier string) bool { return !slices.Contains(accepted, tier) })
	}
	return out
}

// CleanSandboxStore deletes the files of the copies that do not exist any more.
func CleanSandboxStore(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	type gone struct {
		ID      int64
		File    string
		StoreID string
	}
	var all []gone
	stores := map[string]*backupStore{}
	var failed error // One that cannot be deleted does not stop the others.
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, stored_key, COALESCE(stored_in::text, '') FROM sandbox_stored_gone ORDER BY random() LIMIT 100`)
		if err != nil {
			return err
		}
		if all, err = pgx.CollectRows(rows, pgx.RowToStructByPos[gone]); err != nil {
			return err
		}
		for _, it := range all {
			if stores[it.StoreID] == nil {
				store, err := storeOf(ctx, tx, it.StoreID)
				if err != nil {
					failed = errors.Join(failed, err)
					continue
				}
				stores[it.StoreID] = store
			}
		}
		return nil
	}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for _, it := range all {
		if stores[it.StoreID] == nil {
			continue
		}
		if err := stores[it.StoreID].delete(ctx, it.File); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM sandbox_stored_gone WHERE id = $1`, it.ID)
			return err
		}); err != nil {
			return err
		}
	}
	return failed
}
