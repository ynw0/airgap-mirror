package apt

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

type generatedIndex struct{ body []byte }

func (g *generatedIndex) Put(_ context.Context, _, logical string, reader io.Reader) (string, string, int64, error) {
	body, err := io.ReadAll(reader)
	g.body = body
	return logical, shaHex(body), int64(len(body)), err
}

func TestExpandIndexFromSignedCompression(t *testing.T) {
	body := []byte("usr/bin/demo main/demo\n")
	var compressed bytes.Buffer
	gzipWriter := gzip.NewWriter(&compressed)
	if _, err := gzipWriter.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	index := releaseEntry{Path: "main/Contents-amd64", Size: int64(len(body)), SHA256: shaHex(body)}
	gzipEntry := releaseEntry{Path: index.Path + ".gz", Size: int64(compressed.Len()), SHA256: shaHex(compressed.Bytes())}
	base := "dists/bookworm-updates"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+base+"/"+gzipEntry.Path {
			_, _ = w.Write(compressed.Bytes())
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	archives := indexArchives([]releaseEntry{index, gzipEntry})
	store := &generatedIndex{}
	req := ports.AnalyzeRequest{Source: domain.Source{UpstreamURL: server.URL}, Generated: store}
	adapter := New(server.Client())
	location, err := adapter.expandIndex(context.Background(), req, "epoch", base, index, archives[index.Path])
	if err != nil || location != base+"/"+index.Path || !bytes.Equal(body, store.body) {
		t.Fatalf("expanded index = %q, %q, %v", location, store.body, err)
	}
	gzipEntry.SHA256 = shaHex(body)
	if _, err := adapter.expandIndex(context.Background(), req, "epoch", base, index, gzipEntry); err == nil {
		t.Fatal("compressed index with wrong signed digest accepted")
	}
}
