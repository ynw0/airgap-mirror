package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/pack"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

type filePlanRecorder struct {
	ports.PlanStore
	order []string
}

func (p *filePlanRecorder) FinalizeArtifact(_ context.Context, id string, _ int64, _ string) error {
	p.order = append(p.order, id)
	return nil
}
func (p *filePlanRecorder) SetArtifactPackLocation(context.Context, string, domain.PackLocation) error {
	return nil
}

type fileProgressRecorder struct{ ports.DownloadProgressStore }

func (fileProgressRecorder) MarkEntryState(context.Context, domain.DownloadEntryProgress) error {
	return nil
}

func TestOnePackDownloadsFilesConcurrentlyInPlanOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var arrived atomic.Int32
	both := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
			fmt.Fprint(w, r.URL.Path)
		case <-ctx.Done():
			http.Error(w, "等待并发超时", 408)
		}
	}))
	defer srv.Close()
	uuid := func() string {
		id, err := domain.NewID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pth := filepath.Join(t.TempDir(), "one.agp")
	writer, err := pack.Create(pth, domain.PackHeader{PackID: uuid(), EpochID: uuid(), BatchID: uuid()})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	var items []preparedEntry
	for _, path := range []string{"first", "second"} {
		body := "/" + path
		items = append(items, preparedEntry{artifact: domain.Artifact{ID: uuid(), LogicalPath: path, Operation: domain.ArtifactAdd, Size: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body))), UpstreamURL: srv.URL + body}})
	}
	plan := new(filePlanRecorder)
	d := Downloader{Plans: plan, Progress: fileProgressRecorder{}, Fetcher: HTTPFetcher{Client: srv.Client()}}
	if err = d.prepareAndAppend(ctx, writer, pth, items); err != nil {
		t.Fatal(err)
	}
	if len(plan.order) != 2 || plan.order[0] != items[0].artifact.ID || plan.order[1] != items[1].artifact.ID {
		t.Fatalf("写入顺序错误: %v", plan.order)
	}
}
