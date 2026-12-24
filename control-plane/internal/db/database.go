package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return open(ctx, databaseURL, nil)
}

func open(ctx context.Context, databaseURL string, afterConnect func(context.Context, *pgx.Conn) error) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	config.MaxConns = 10
	config.MinConns = 1
	config.MaxConnLifetime = 30 * time.Minute
	config.MaxConnIdleTime = 5 * time.Minute
	config.HealthCheckPeriod = 30 * time.Second
	config.AfterConnect = afterConnect

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create PostgreSQL pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return pool, nil
}

func Migrate(databaseURL string) error {
	source, err := iofs.New(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("load embedded migrations: %w", err)
	}

	migration, err := migrate.NewWithSourceInstance("iofs", source, databaseURL)
	if err != nil {
		return fmt.Errorf("initialize migrations: %w", err)
	}
	defer migration.Close()

	if err := migration.Up(); err != nil && err != migrate.ErrNoChange {
		// Interceptamos errores de Postgres
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			// 42501 = insufficient_privilege (Error de permisos)
			if pgErr.Code == "42501" {
				return fmt.Errorf(
					"migration failed: permission denied (Postgres code 42501).\n"+
						"Hint: The user in MIGRATION_DATABASE_URL must be the database OWNER or have explicit GRANT privileges.\n"+
						"Underlying error: %w", 
					err,
				)
			}
			// 42P01 = undefined_table (Falta de migraciones anteriores)
			if pgErr.Code == "42P01" {
				return fmt.Errorf(
					"migration failed: table does not exist (Postgres code 42P01).\n"+
						"Hint: Your database schema might be out of sync. Try dropping the volume or running a baseline migration.\n"+
						"Underlying error: %w", 
					err,
				)
			}
		}
		return fmt.Errorf("apply migrations: %w", err)
	}
	return ensureRuntimeAccess(context.Background(), databaseURL)
}
