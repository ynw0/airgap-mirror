package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

func (c *ClientStore) DownloadPolicy(ctx context.Context, id string) (domain.DownloadPolicy, error) {
	var policy domain.DownloadPolicy
	var body []byte
	err := c.DB.QueryRowContext(ctx, `SELECT policy_json FROM download_policies WHERE epoch_id=?`, id).Scan(&body)
	if err == sql.ErrNoRows {
		return domain.DownloadPolicy{TimeoutSeconds: domain.DefaultDownloadTimeoutSeconds, Retries: domain.DefaultDownloadRetries}, nil
	}
	if err != nil {
		return policy, err
	}
	err = json.Unmarshal(body, &policy)
	return policy, err
}

func (c *ClientStore) DeleteLocalEpoch(ctx context.Context, id string) error {
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM download_attempts WHERE artifact_id IN (SELECT id FROM planned_artifacts WHERE epoch_id=?)`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM workset_keys WHERE namespace LIKE '%:' || ? OR namespace LIKE '%:' || ? || ':%'`, id, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM download_epochs WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
