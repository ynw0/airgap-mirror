package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

// DeleteSource 删除源的控制面记录。仓库目录中的文件不删除。
func (s *ServerStore) DeleteSource(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("source id is required: %w", domain.ErrInvalid)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT active_epoch_id FROM source_states WHERE source_id=?`, id).Scan(&active)
	if err != nil {
		return mapNotFound(err)
	}
	if active.Valid && active.String != "" {
		return fmt.Errorf("source %s has active epoch %s: %w", id, active.String, domain.ErrConflict)
	}
	if err = rejectActiveCount(tx, ctx, `SELECT COUNT(*) FROM epochs WHERE source_id=? AND status NOT IN('COMPLETE','FAILED','CANCELLED')`, id, "unfinished epoch"); err != nil {
		return err
	}
	if err = rejectActiveCount(tx, ctx, `SELECT COUNT(*) FROM import_sessions WHERE source_id=? AND status NOT IN('BATCH_IMPORTED','CANCELLED')`, id, "unfinished import"); err != nil {
		return err
	}
	if err = rejectActiveCount(tx, ctx, `SELECT COUNT(*) FROM maintenance_jobs WHERE source_id=? AND status IN('QUEUED','RUNNING')`, id, "active maintenance"); err != nil {
		return err
	}
	stmts := []string{
		`DELETE FROM import_packs WHERE session_id IN (SELECT id FROM import_sessions WHERE source_id=?)`,
		`DELETE FROM imported_entries WHERE source_id=?`,
		`DELETE FROM publish_metadata_entries WHERE source_id=?`,
		`DELETE FROM import_sessions WHERE source_id=?`,
		`DELETE FROM packs WHERE epoch_id IN (SELECT id FROM epochs WHERE source_id=?)`,
		`DELETE FROM batches WHERE source_id=?`,
		`DELETE FROM publish_units WHERE source_id=?`,
		`DELETE FROM epochs WHERE source_id=?`,
		`DELETE FROM audit_logs WHERE source_id=?`,
		`DELETE FROM catalog_entries WHERE source_id=?`,
		`DELETE FROM maintenance_jobs WHERE source_id=?`,
		`DELETE FROM source_states WHERE source_id=?`,
		`DELETE FROM sources WHERE id=?`,
	}
	for _, q := range stmts {
		if _, err = tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func rejectActiveCount(tx *sql.Tx, ctx context.Context, query, sourceID, label string) error {
	var n int
	if err := tx.QueryRowContext(ctx, query, sourceID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("source %s has %s: %w", sourceID, label, domain.ErrConflict)
	}
	return nil
}
