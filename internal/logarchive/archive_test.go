package logarchive

import (
	"context"
	"database/sql"
	"encoding/json"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArchiveOverdueOnRestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(root, "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE download_epochs(id TEXT,status TEXT,created_at TEXT,error_text TEXT,source_id TEXT,total_bytes INTEGER,total_objects INTEGER)"); err != nil {
		t.Fatal(err)
	}
	a, err := Open(ctx, db, filepath.Join(root, "archive"), false)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err = db.Exec("UPDATE log_period SET start=?", start.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if err = a.Record(ctx, "下载", "已完成"); err != nil {
		t.Fatal(err)
	}
	if err = a.rotate(ctx, start.AddDate(0, 11, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(a.Dir); !os.IsNotExist(err) {
		t.Fatalf("unexpected archive before due date: %v", err)
	}
	now := start.AddDate(1, 1, 0)
	if err = a.rotate(ctx, now); err != nil {
		t.Fatal(err)
	}
	if err = a.rotate(ctx, now); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(a.Dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("archive files %v: %v", files, err)
	}
	b, err := os.ReadFile(filepath.Join(a.Dir, files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var row journalRow
	if err = json.Unmarshal(b, &row); err != nil || row.Message != "下载" || row.State != "已完成" {
		t.Fatalf("archive record: %+v, %v", row, err)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM activity_journal").Scan(&count); err != nil || count != 0 {
		t.Fatalf("pending %d: %v", count, err)
	}
}
