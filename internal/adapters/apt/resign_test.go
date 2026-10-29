package apt

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestResignRepositoryReplacesInRelease(t *testing.T) {
	key := writeTempPrivateKey(t)
	root := t.TempDir()
	dir := filepath.Join(root, "dists", "bookworm")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	release := []byte("Origin: Debian\nSuite: bookworm\nArchitectures: amd64\nComponents: main\n")
	if err := os.WriteFile(filepath.Join(dir, "Release"), release, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "InRelease"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	pool := filepath.Join(root, "pool", "main", "a.deb")
	if err := os.MkdirAll(filepath.Dir(pool), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pool, []byte("deb"), 0644); err != nil {
		t.Fatal(err)
	}
	items, err := ResignRepository(root, key)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Error != "" || items[0].Suite != "bookworm" {
		t.Fatalf("%+v", items)
	}
	signed, err := os.ReadFile(filepath.Join(dir, "InRelease"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := clearSignedBody(signed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimRight(plain, "\n"), bytes.TrimRight(release, "\n")) {
		t.Fatalf("body changed:\n%s", plain)
	}
	got, err := os.ReadFile(pool)
	if err != nil || string(got) != "deb" {
		t.Fatalf("pool changed: %q %v", got, err)
	}
}
