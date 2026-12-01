package logarchive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Archive struct {
	DB  *sql.DB
	Dir string
}
type Settings struct {
	Months    int    `json:"months"`
	Directory string `json:"directory"`
}

// 日志和界面列表分开保存；任务状态变更与日志写入属于同一个 SQLite 事务。
func Open(ctx context.Context, db *sql.DB, dir string, server bool) (*Archive, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS log_period(id INTEGER PRIMARY KEY CHECK(id=1),months INTEGER NOT NULL,start TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS activity_journal(id INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,kind TEXT NOT NULL,record_id TEXT NOT NULL,state TEXT NOT NULL,message TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO log_period VALUES(1,12,?)", time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	fresh, _ := result.RowsAffected()
	tables := []string{"download_epochs"}
	if server {
		tables = []string{"epochs", "maintenance_jobs", "state_export_jobs"}
	}
	// 同时记录任务来源和结果计数，列表清理后归档仍可用于追溯。
	details := map[string]string{
		"epochs":            "json_object('sourceId',$source_id,'totalBytes',$total_bytes,'objects',$total_objects,'error',$error_text)",
		"download_epochs":   "json_object('sourceId',$source_id,'totalBytes',$total_bytes,'objects',$total_objects,'error',$error_text)",
		"maintenance_jobs":  "json_object('sourceId',$source_id,'kind',$kind,'scannedObjects',$scanned_objects,'scannedBytes',$scanned_bytes,'candidateObjects',$candidate_objects,'affectedObjects',$affected_objects,'error',$error_text)",
		"state_export_jobs": "json_object('sources',CAST($source_ids AS TEXT),'stage',$stage,'completedSources',$completed_sources,'totalSources',$total_sources,'error',$error_text)",
	}
	for _, table := range tables {
		for _, event := range []string{"INSERT", "UPDATE"} {
			condition := ""
			if event == "UPDATE" {
				condition = " WHEN OLD.status <> NEW.status"
			}
			q := fmt.Sprintf("CREATE TRIGGER IF NOT EXISTS journal_%s_%s AFTER %s ON %s%s BEGIN INSERT INTO activity_journal(at,kind,record_id,state,message) VALUES(strftime('%%Y-%%m-%%dT%%H:%%M:%%fZ','now'),'%s',NEW.id,NEW.status,%s); END", table, event, event, table, condition, table, strings.ReplaceAll(details[table], "$", "NEW."))
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return nil, err
			}
		}
		if fresh == 1 {
			if _, err = tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO activity_journal(at,kind,record_id,state,message) SELECT created_at,'%s',id,status,%s FROM %s", table, strings.ReplaceAll(details[table], "$", ""), table)); err != nil {
				return nil, err
			}
		}
	}
	if server {
		if _, err = tx.ExecContext(ctx, `CREATE TRIGGER IF NOT EXISTS journal_audit AFTER INSERT ON audit_logs BEGIN INSERT INTO activity_journal(at,kind,record_id,state,message) VALUES(NEW.created_at,NEW.kind,NEW.id,'',json_object('message',NEW.message,'sourceId',NEW.source_id,'epochId',NEW.epoch_id,'batchId',NEW.batch_id,'detail',CAST(NEW.detail AS TEXT))); END`); err != nil {
			return nil, err
		}
		if fresh == 1 {
			if _, err = tx.ExecContext(ctx, "INSERT INTO activity_journal(at,kind,record_id,state,message) SELECT created_at,kind,id,'',json_object('message',message,'sourceId',source_id,'epochId',epoch_id,'batchId',batch_id,'detail',CAST(detail AS TEXT)) FROM audit_logs"); err != nil {
				return nil, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &Archive{db, dir}, nil
}
func (a *Archive) Settings(ctx context.Context) (Settings, error) {
	s := Settings{Directory: a.Dir}
	err := a.DB.QueryRowContext(ctx, "SELECT months FROM log_period WHERE id=1").Scan(&s.Months)
	return s, err
}
func (a *Archive) Set(ctx context.Context, months int) error {
	if months < 1 || months > 120 {
		return fmt.Errorf("归档周期须为 1 至 120 个月")
	}
	_, err := a.DB.ExecContext(ctx, "UPDATE log_period SET months=? WHERE id=1", months)
	return err
}
func (a *Archive) Record(ctx context.Context, action, state string) error {
	if action == "" || len(action) > 512 || len(state) > 512 {
		return fmt.Errorf("操作记录无效")
	}
	_, err := a.DB.ExecContext(ctx, "INSERT INTO activity_journal(at,kind,record_id,state,message) VALUES(?,'操作','',?,?)", time.Now().UTC().Format(time.RFC3339Nano), state, action)
	return err
}
func (a *Archive) Run(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := a.rotate(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Printf("日志归档失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type journalRow struct {
	Seq                            int64 `json:"-"`
	Time, Kind, ID, State, Message string
}

func (a *Archive) readPage(ctx context.Context, after, until int64) ([]journalRow, error) {
	rows, err := a.DB.QueryContext(ctx, "SELECT id,at,kind,record_id,state,message FROM activity_journal WHERE id>? AND id<=? ORDER BY id LIMIT 256", after, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var page []journalRow
	for rows.Next() {
		var r journalRow
		if err = rows.Scan(&r.Seq, &r.Time, &r.Kind, &r.ID, &r.State, &r.Message); err != nil {
			return nil, err
		}
		page = append(page, r)
	}
	return page, rows.Err()
}

func (a *Archive) rotate(ctx context.Context, now time.Time) error {
	var months int
	var start string
	if err := a.DB.QueryRowContext(ctx, "SELECT months,start FROM log_period WHERE id=1").Scan(&months, &start); err != nil {
		return err
	}
	begin, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return err
	}
	if now.Before(begin.AddDate(0, months, 0)) {
		return nil
	}
	// 固定本轮归档的上界；写文件期间产生的日志留待下期。
	var until int64
	if err = a.DB.QueryRowContext(ctx, "SELECT COALESCE(MAX(id),0) FROM activity_journal").Scan(&until); err != nil {
		return err
	}
	if err = os.MkdirAll(a.Dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(a.Dir, ".archive-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	encoder := json.NewEncoder(f)
	for after := int64(0); after < until; {
		page, err := a.readPage(ctx, after, until)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if err = encoder.Encode(row); err != nil {
				return err
			}
			after = row.Seq
		}
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE log_period SET start=? WHERE id=1 AND start=? AND months=?", now.Format(time.RFC3339Nano), start, months)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil
	}
	if err = os.Rename(f.Name(), filepath.Join(a.Dir, "log-"+begin.Format("20060102T150405.000000000Z")+".jsonl")); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM activity_journal WHERE id<=?", until); err != nil {
		return err
	}
	return tx.Commit()
}
