package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
)

// ReadinessCheck reports whether the database answers a query.
type ReadinessCheck struct {
	db *sql.DB
	// own is set when db belongs to the check and Close has to close it.
	own bool
}

// NewReadinessCheck returns the check behind /readyz. On PostgreSQL it
// keeps one connection of its own, outside the pool of gormDB: when
// every pool connection is busy with client requests, a probe sharing
// the pool would wait behind them, time out and take a replica that
// still serves out of the Service. SQLite answers from the gormDB pool,
// which has no such limit.
func NewReadinessCheck(connection string, gormDB *gorm.DB) (*ReadinessCheck, error) {
	dialect, err := DialectFromDSN(connection)
	if err != nil {
		return nil, err
	}

	if dialect != Postgres {
		pool, err := gormDB.DB()
		if err != nil {
			return nil, fmt.Errorf("can't get database pool: %w", err)
		}

		return &ReadinessCheck{db: pool}, nil
	}

	config, err := pgx.ParseConfig(connection)
	if err != nil {
		return nil, fmt.Errorf("can't parse the database DSN: %w", err)
	}

	db := stdlib.OpenDB(*config)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	return &ReadinessCheck{db: db, own: true}, nil
}

// Check runs SELECT 1 and returns its error.
func (r *ReadinessCheck) Check(ctx context.Context) error {
	if _, err := r.db.ExecContext(ctx, "SELECT 1"); err != nil {
		return fmt.Errorf("database not ready: %w", err)
	}

	return nil
}

// Close closes the connection the check keeps of its own, if any.
func (r *ReadinessCheck) Close() error {
	if !r.own {
		return nil
	}

	if err := r.db.Close(); err != nil {
		return fmt.Errorf("can't close the readiness connection: %w", err)
	}

	return nil
}
