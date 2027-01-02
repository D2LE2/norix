package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ProjectConnection is an app that has the address of a database of its environment in a variable (#823). Only
// the two ids leave the server.
type ProjectConnection struct {
	AppID      string `json:"app_id"`
	DatabaseID string `json:"database_id"`
}

// ListProjectConnections looks for the databases of a project in the variables of its apps.
func ListProjectConnections(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) ([]ProjectConnection, error) {
	out := []ProjectConnection{}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The id comes from the address of the browser, so it may be anything.
		err := tx.QueryRow(ctx, `SELECT FROM projects WHERE id::text = $1`, projectID).Scan()
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrProjectNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text, environment_id::text FROM managed_databases WHERE project_id = $1::uuid AND status <> 'deleting' ORDER BY name, id`, projectID)
		if err != nil {
			return err
		}
		type database struct{ ID, EnvironmentID string }
		databases, err := pgx.CollectRows(rows, pgx.RowToStructByPos[database])
		if err != nil || len(databases) == 0 {
			return err
		}
		return eachAppVariables(ctx, tx, tenantID, projectID, "", func(app appOfDatabase, variables map[string]string) {
			var hosts []string
			for _, value := range variables {
				hosts = append(hosts, hostsOf(value)...)
			}
			for _, item := range databases {
				if item.EnvironmentID == app.environmentID && slices.Contains(hosts, ManagedDBContainerName(item.ID)) {
					out = append(out, ProjectConnection{app.id, item.ID})
				}
			}
		})
	})
	if err != nil {
		return nil, fmt.Errorf("connections of a project: %w", err)
	}
	return out, nil
}

// hostsOf returns the servers that the value of a variable names: the ones of its addresses or, without an
// address, each whole word, as in "db:5432" or "host=db port=5432". A password can have any sign, so url.Parse
// would refuse some addresses that the apps use.
func hostsOf(value string) []string {
	value = strings.ToLower(value)
	name := func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	}
	_, rest, isAddress := strings.Cut(value, "://")
	if !isAddress {
		return strings.FieldsFunc(value, name)
	}
	var hosts []string
	for isAddress {
		var server string
		server, rest, isAddress = strings.Cut(rest, "://")
		if end := strings.IndexAny(server, "/?#\"' \n"); end >= 0 {
			server = server[:end]
		}
		server = server[strings.LastIndex(server, "@")+1:]
		for _, one := range strings.Split(server, ",") {
			host, _, _ := strings.Cut(one, ":")
			hosts = append(hosts, host)
		}
	}
	return hosts
}
