package apt

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/openpgp"
	"golang.org/x/crypto/openpgp/armor"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

func writeTempPrivateKey(t *testing.T) string {
	t.Helper()
	entity, err := openpgp.NewEntity("test", "", "test@example", nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PrivateKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = entity.SerializePrivate(w, nil); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "apt.key")
	if err = os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMaterializeMetadataClearsignsRelease(t *testing.T) {
	keyPath := writeTempPrivateKey(t)
	root := t.TempDir()
	releaseDir := filepath.Join(root, "dists", "bookworm")
	if err := os.MkdirAll(releaseDir, 0755); err != nil {
		t.Fatal(err)
	}
	release := []byte("Origin: Airgap Mirror\nSuite: bookworm\nArchitectures: amd64\nComponents: main\nAcquire-By-Hash: no\nSHA256:\n")
	if err := os.WriteFile(filepath.Join(releaseDir, "Release"), release, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := jsonConfig(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	src := domain.Source{
		Type: domain.SourceAPT, Provider: Provider, RootPath: root,
		UpstreamURL: "https://deb.debian.org/debian", PublicURL: "https://repo.internal/apt",
		ConfigJSON: cfg,
	}
	files, err := New(nil).MaterializeMetadata(context.Background(), ports.MetadataRequest{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].LogicalPath != "dists/bookworm/InRelease" {
		t.Fatalf("%+v", files)
	}
	plain, err := clearSignedBody(files[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plain, release) && !bytes.Equal(bytes.TrimRight(plain, "\n"), bytes.TrimRight(release, "\n")) {
		t.Fatalf("signed body mismatch:\n%s\n---\n%s", plain, release)
	}
}

func TestValidateConfigOpensKeyOnlyWithRootPath(t *testing.T) {
	a := New(nil)
	src := domain.Source{
		Type: domain.SourceAPT, Provider: Provider,
		UpstreamURL: "https://deb.debian.org/debian", PublicURL: "https://repo.internal/apt",
		ConfigJSON: mustJSONConfig("/no/such/airgap-apt.key"),
	}
	if err := a.ValidateConfig(context.Background(), src); err != nil {
		t.Fatalf("path syntax without rootPath must pass, got %v", err)
	}
	src.RootPath = t.TempDir()
	if err := a.ValidateConfig(context.Background(), src); err == nil {
		t.Fatal("missing key file must fail when rootPath is set")
	}
	src.ConfigJSON = mustJSONConfig(writeTempPrivateKey(t))
	if err := a.ValidateConfig(context.Background(), src); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedSigningKeyRejected(t *testing.T) {
	entity, err := openpgp.NewEntity("enc", "", "enc@example", nil)
	if err != nil {
		t.Fatal(err)
	}
	entity.PrivateKey.Encrypted = true
	if err = assertUsablePrivateKey(entity); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Fatalf("encrypted key must be rejected, got %v", err)
	}
}

func jsonConfig(keyPath string) ([]byte, error) {
	return json.Marshal(map[string]any{
		"suite": "bookworm", "releaseMode": "inrelease", "gcOwnsPool": false,
		"architectures": []string{"amd64"}, "components": []string{"main"},
		"includeSource": false, "signingKeyFile": keyPath,
	})
}

func mustJSONConfig(keyPath string) []byte {
	b, err := jsonConfig(keyPath)
	if err != nil {
		panic(err)
	}
	return b
}
