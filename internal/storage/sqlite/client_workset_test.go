package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestClientWorksetWalkReleasesSingleConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "client.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := InitClient(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := NewClientStore(db)
	want := []string{""}
	for i := 0; i < 2*worksetPageSize; i++ {
		want = append(want, fmt.Sprintf("%04d", i))
	}
	for _, key := range want {
		if err := store.Put(ctx, "input", key, "value:"+key); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"keys", "values"} {
		t.Run(name, func(t *testing.T) {
			var seen int
			visit := func(key, value string) error {
				if seen >= len(want) || key != want[seen] || value != "value:"+key {
					t.Fatalf("unexpected item %d: %q %q", seen, key, value)
				}
				seen++
				return store.Put(ctx, "output-"+name, key, value)
			}
			var err error
			if name == "keys" {
				err = store.Walk(ctx, "input", func(key string) error { return visit(key, "value:"+key) })
			} else {
				err = store.WalkValues(ctx, "input", visit)
			}
			if err != nil || seen != len(want) {
				t.Fatalf("visited %d/%d: %v", seen, len(want), err)
			}
		})
	}
}
