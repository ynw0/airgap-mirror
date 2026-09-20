package apt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

type memWorkset struct {
	keys map[string]map[string]struct{}
}

func (w *memWorkset) Reset(_ context.Context, ns string) error {
	if w.keys == nil {
		w.keys = map[string]map[string]struct{}{}
	}
	w.keys[ns] = map[string]struct{}{}
	return nil
}
func (w *memWorkset) Add(_ context.Context, ns, key string) (bool, error) {
	if w.keys[ns] == nil {
		w.keys[ns] = map[string]struct{}{}
	}
	if _, ok := w.keys[ns][key]; ok {
		return false, nil
	}
	w.keys[ns][key] = struct{}{}
	return true, nil
}
func (*memWorkset) Walk(context.Context, string, func(string) error) error { return nil }
func (*memWorkset) Put(context.Context, string, string, string) error      { return nil }
func (*memWorkset) WalkValues(context.Context, string, func(string, string) error) error {
	return nil
}

type emptyCatalog struct{}

func (emptyCatalog) Get(context.Context, string, string) (domain.CatalogEntry, error) {
	return domain.CatalogEntry{}, domain.ErrNotFound
}
func (emptyCatalog) ListByPackage(context.Context, string, string) ([]domain.CatalogEntry, error) {
	return nil, nil
}
func (emptyCatalog) Upsert(context.Context, domain.CatalogEntry) error { return nil }
func (emptyCatalog) Delete(context.Context, string, string) error      { return nil }
func (emptyCatalog) Stats(context.Context, string) (domain.CatalogStats, error) {
	return domain.CatalogStats{}, nil
}

type memSink struct{ arts []domain.Artifact }

func (*memSink) Begin(context.Context, domain.Epoch, string) error { return nil }
func (*memSink) PutPublishUnit(context.Context, domain.PublishUnit) error {
	return nil
}
func (m *memSink) PutArtifact(_ context.Context, a domain.Artifact) error {
	m.arts = append(m.arts, a)
	return nil
}
func (*memSink) Commit(context.Context, domain.EpochPlan) error { return nil }
func (*memSink) Abort(context.Context, string, error) error     { return nil }

type memGen struct{ dir string }

func (g memGen) Put(_ context.Context, _, logical string, content []byte) (string, string, int64, error) {
	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	name := strings.ReplaceAll(logical, "/", "_")
	path := filepath.Join(g.dir, name)
	if err := os.WriteFile(path, content, 0644); err != nil {
		return "", "", 0, err
	}
	return path, sha, int64(len(content)), nil
}

func packagesRecord(name, arch, filename, sha string, size int) string {
	return "Package: " + name + "\nVersion: 1\nArchitecture: " + arch + "\nFilename: " + filename + "\nSize: " + strconv.Itoa(size) + "\nSHA256: " + sha + "\n"
}

func fakeInRelease(plain []byte) []byte {
	var b strings.Builder
	b.WriteString("-----BEGIN PGP SIGNED MESSAGE-----\nHash: SHA256\n\n")
	b.Write(plain)
	if !strings.HasSuffix(string(plain), "\n") {
		b.WriteByte('\n')
	}
	b.WriteString("-----BEGIN PGP SIGNATURE-----\n\nAAAA\n-----END PGP SIGNATURE-----\n")
	return []byte(b.String())
}

func containsPath(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

func TestAnalyzePlansSubsetAndGeneratedRelease(t *testing.T) {
	amdDeb := []byte("amd64-deb")
	armDeb := []byte("arm64-deb")
	amdSHA := shaHex(amdDeb)
	armSHA := shaHex(armDeb)
	amdPkg := packagesRecord("foo", "amd64", "pool/main/f/foo_1_amd64.deb", amdSHA, len(amdDeb))
	armPkg := packagesRecord("foo", "arm64", "pool/main/f/foo_1_arm64.deb", armSHA, len(armDeb))
	amdSum := shaHex([]byte(amdPkg))
	armSum := shaHex([]byte(armPkg))
	plain := "Suite: bookworm\nArchitectures: amd64 arm64\nComponents: main\nSHA256:\n " +
		amdSum + " " + strconv.Itoa(len(amdPkg)) + " main/binary-amd64/Packages\n " +
		armSum + " " + strconv.Itoa(len(armPkg)) + " main/binary-arm64/Packages\n"
	inrelease := fakeInRelease([]byte(plain))

	mux := http.NewServeMux()
	mux.HandleFunc("/dists/bookworm/InRelease", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(inrelease) })
	mux.HandleFunc("/dists/bookworm/main/binary-amd64/Packages", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(amdPkg))
	})
	mux.HandleFunc("/dists/bookworm/main/binary-arm64/Packages", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(armPkg))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg, err := json.Marshal(map[string]any{
		"suite": "bookworm", "releaseMode": "inrelease", "gcOwnsPool": false,
		"architectures": []string{"amd64"}, "components": []string{"main"},
		"includeSource": false, "signingKeyFile": "/etc/airgap-mirror/apt.key",
	})
	if err != nil {
		t.Fatal(err)
	}
	src := domain.Source{
		ID: "src-apt", Type: domain.SourceAPT, Provider: Provider,
		UpstreamURL: srv.URL, PublicURL: "https://repo.internal/apt", ConfigJSON: cfg,
	}
	sink := &memSink{}
	gen := memGen{dir: t.TempDir()}
	a := New(srv.Client())
	plan, err := a.Analyze(context.Background(), ports.AnalyzeRequest{
		Source: src, Workset: &memWorkset{}, Catalog: emptyCatalog{}, Generated: gen,
	}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Epoch.TargetCursor.Kind != cursorKind {
		t.Fatalf("cursor kind %s", plan.Epoch.TargetCursor.Kind)
	}
	var paths []string
	for _, art := range sink.arts {
		paths = append(paths, art.LogicalPath)
		if strings.Contains(art.LogicalPath, "InRelease") || strings.Contains(art.LogicalPath, "arm64") {
			t.Fatalf("subset plan leaked %s", art.LogicalPath)
		}
	}
	if !containsPath(paths, "pool/main/f/foo_1_amd64.deb") {
		t.Fatalf("amd64 deb missing: %v", paths)
	}
	if !containsPath(paths, "dists/bookworm/main/binary-amd64/Packages") {
		t.Fatalf("generated Packages missing: %v", paths)
	}
	if !containsPath(paths, "dists/bookworm/Release") {
		t.Fatalf("generated Release missing: %v", paths)
	}
	var releaseArt domain.Artifact
	for _, art := range sink.arts {
		if art.LogicalPath == "dists/bookworm/Release" {
			releaseArt = art
		}
	}
	body, err := os.ReadFile(releaseArt.LocalSourcePath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseRelease(body)
	if err != nil {
		t.Fatal(err)
	}
	if doc.AcquireByHash {
		t.Fatal("generated Release must disable Acquire-By-Hash")
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Path != "main/binary-amd64/Packages" {
		t.Fatalf("Release entries %+v", doc.Entries)
	}
}

func TestRenderReleaseRoundTrip(t *testing.T) {
	cfg := Config{Suite: "bookworm", Architectures: []string{"amd64"}, Components: []string{"main"}}
	sum := sha256.Sum256([]byte("packages"))
	body := renderRelease(cfg, time.Unix(0, 0).UTC(), []releaseEntry{{Path: "main/binary-amd64/Packages", Size: 8, SHA256: hex.EncodeToString(sum[:])}})
	if !bytes.Contains(body, []byte("Acquire-By-Hash: no")) {
		t.Fatalf("missing Acquire-By-Hash: %s", body)
	}
	doc, err := parseRelease(body)
	if err != nil {
		t.Fatal(err)
	}
	if doc.AcquireByHash || len(doc.Entries) != 1 {
		t.Fatalf("%+v", doc)
	}
}
