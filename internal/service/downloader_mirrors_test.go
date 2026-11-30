package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

func TestMirrorURLsPreserveRepositoryPaths(t *testing.T) {
	for _, tc := range []struct {
		name, primary, source, logical, mirror, want string
	}{
		{"APT", "https://apt.example/debian", "https://apt.example/debian/dists/stable/InRelease", "dists/stable/InRelease", "https://mirror.example/apt", "https://mirror.example/apt/dists/stable/InRelease"},
		{"PyPI", "https://index.example/simple", "https://files.example/packages/ab/demo.whl", "packages/ab/demo.whl", "https://mirror.example/pypi", "https://mirror.example/pypi/packages/ab/demo.whl"},
		{"npm", "https://registry.example/repository/npm", "https://registry.example/repository/npm/@scope/pkg/-/pkg.tgz", "repository/npm/@scope/pkg/-/pkg.tgz", "https://mirror.example/npm", "https://mirror.example/npm/@scope/pkg/-/pkg.tgz"},
		{"Maven", "https://index.example/maven2", "https://files.example/download/4", "org/demo/app.jar", "https://mirror.example/central", "https://mirror.example/central/org/demo/app.jar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := domain.Artifact{LogicalPath: tc.logical, UpstreamURL: tc.source}
			got := mirrorURLs(a, domain.DownloadPolicy{PrimaryRoot: tc.primary, Mirrors: []string{tc.mirror}})
			if !slices.Equal(got, []string{tc.source, tc.want}) {
				t.Fatalf("addresses = %v", got)
			}
		})
	}
}

func TestDownloadMirrorsRetryInOrderAndVerify(t *testing.T) {
	content := "package"
	var requested []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requested = append(requested, r.URL.Path)
		switch r.URL.Path {
		case "/primary/pool/demo":
			if len(requested) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case "/mirror-a/pool/demo":
			if r.Header.Get("Range") != "" {
				t.Error("备用镜像不应收到上一镜像的 Range")
			}
			_, _ = fmt.Fprint(w, "corrupt")
		case "/mirror-b/pool/demo":
			_, _ = fmt.Fprint(w, content)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	primary := server.URL + "/primary"
	artifact := domain.Artifact{ID: "demo", LogicalPath: "pool/demo", UpstreamURL: primary + "/pool/demo", Size: int64(len(content)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
	tmp := filepath.Join(t.TempDir(), "demo.part")
	if err := os.WriteFile(tmp, []byte(content[:2]), 0644); err != nil {
		t.Fatal(err)
	}
	progress := &checkpointProgress{state: domain.DownloadEntryProgress{EntryID: artifact.ID, Downloaded: 2, ETag: `"primary"`, UpstreamURL: artifact.UpstreamURL}}
	d := Downloader{
		Fetcher: HTTPFetcher{Client: server.Client()}, Progress: progress,
		Policy: domain.DownloadPolicy{PrimaryRoot: primary, Mirrors: []string{server.URL + "/mirror-a", server.URL + "/mirror-b"}, TimeoutSeconds: 30, Retries: 1},
	}
	digest, size, err := d.downloadArtifact(context.Background(), artifact, tmp, progress.state)
	if err != nil || digest != artifact.SHA256 || size != artifact.Size {
		t.Fatalf("download: %s, %d, %v", digest, size, err)
	}
	want := []string{"/primary/pool/demo", "/primary/pool/demo", "/mirror-a/pool/demo", "/mirror-b/pool/demo"}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(requested, want) {
		t.Fatalf("requests = %v, want %v", requested, want)
	}
}
