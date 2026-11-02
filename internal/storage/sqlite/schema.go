package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed server_schema.sql
var serverSchema string

//go:embed maintenance_schema.sql
var maintenanceSchema string

//go:embed client_schema.sql
var clientSchema string

func InitServer(ctx context.Context, db *sql.DB) error {
	if err := initSchema(ctx, db, serverSchema); err != nil {
		return err
	}
	if err := widenSourceTypes(ctx, db); err != nil {
		return err
	}
	return initSchema(ctx, db, maintenanceSchema)
}

// widenSourceTypes 给已经建好的库补上 conda、gradle、jenkins。SQLite 不能直接改检查约束。
func widenSourceTypes(ctx context.Context, db *sql.DB) error {
	var createSQL string
	err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type='table' AND name='sources'`).Scan(&createSQL)
	if err == sql.ErrNoRows || createSQL == "" {
		return nil
	}
	if err != nil {
		return err
	}
	if strings.Contains(createSQL, "'conda'") {
		return nil
	}
	if _, err = db.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer db.ExecContext(ctx, `PRAGMA foreign_keys=ON`)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE sources_new(
		  id TEXT PRIMARY KEY,
		  name TEXT NOT NULL,
		  type TEXT NOT NULL CHECK(type IN('apt','pypi','npm','maven','conda','gradle','jenkins')),
		  provider TEXT NOT NULL,
		  upstream_url TEXT NOT NULL,
		  root_path TEXT NOT NULL,
		  public_url TEXT NOT NULL,
		  enabled INTEGER NOT NULL CHECK(enabled IN(0,1)),
		  config_json BLOB NOT NULL,
		  created_at TEXT NOT NULL,
		  updated_at TEXT NOT NULL
		)`,
		`INSERT INTO sources_new(id,name,type,provider,upstream_url,root_path,public_url,enabled,config_json,created_at,updated_at)
		 SELECT id,name,type,provider,upstream_url,root_path,public_url,enabled,config_json,created_at,updated_at FROM sources`,
		`DROP TABLE sources`,
		`ALTER TABLE sources_new RENAME TO sources`,
	}
	for _, statement := range statements {
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("widen source types: %w", err)
		}
	}
	return tx.Commit()
}

func InitClient(ctx context.Context, db *sql.DB) error { return initSchema(ctx, db, clientSchema) }

func initSchema(ctx context.Context, db *sql.DB, schema string) error {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("initialize sqlite schema: %w", err)
	}
	return nil
}
