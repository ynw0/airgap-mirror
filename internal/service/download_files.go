package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/pack"
)

type preparedEntry struct {
	artifact   domain.Artifact
	state      domain.DownloadEntryProgress
	sourcePath string
	temporary  bool
	sha        string
	size       int64
}

// 每个文件独立下载和校验，只有写包阶段按计划顺序执行。
func (d Downloader) prepareAndAppend(ctx context.Context, w *pack.Writer, pth string, items []preparedEntry) error {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var first error
	var once sync.Once
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		go func(item *preparedEntry) {
			defer wg.Done()
			if err := d.prepareEntry(child, pth, item); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		}(&items[i])
	}
	wg.Wait()
	if first != nil {
		return first
	}
	for _, item := range items {
		if err := d.appendEntry(ctx, w, item); err != nil {
			return err
		}
	}
	return nil
}
func (d Downloader) prepareEntry(ctx context.Context, pth string, item *preparedEntry) error {
	a, st := item.artifact, item.state
	tmp := pth + "." + a.ID + ".part"
	sourcePath := tmp
	removeSource := true
	var sha string
	var size int64
	var materializeErr error
	switch {
	case a.LocalSourcePath != "" && a.UpstreamURL != "":
		return fmt.Errorf("artifact %s has both local and upstream sources: %w", a.ID, domain.ErrInvalid)
	case a.LocalSourcePath != "":
		sourcePath = a.LocalSourcePath
		removeSource = false
		sha, size, materializeErr = verifyFile(sourcePath, a.UpstreamIntegrity)
		if materializeErr == nil && (size != a.Size || a.SHA256 == "" || sha != strings.ToLower(a.SHA256)) {
			materializeErr = fmt.Errorf("generated artifact %s integrity mismatch: %w", a.ID, domain.ErrConflict)
		}
	case a.UpstreamURL != "":
		sha, size, materializeErr = d.downloadArtifact(ctx, a, tmp, st)
	default:
		return fmt.Errorf("artifact %s has no content source: %w", a.ID, domain.ErrInvalid)
	}
	if materializeErr != nil {
		return fmt.Errorf("读取文件 %s: %w", a.LogicalPath, materializeErr)
	}

	item.sourcePath, item.temporary, item.sha, item.size = sourcePath, removeSource, sha, size
	if removeSource {
		// 同组其他文件可能失败，已完成的文件必须可以在下一次继续使用。
		f, err := os.OpenFile(sourcePath, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		err = f.Sync()
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		return d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadDownloading, Downloaded: size})
	}
	return nil
}
func (d Downloader) appendEntry(ctx context.Context, w *pack.Writer, item preparedEntry) error {
	a, sourcePath, removeSource, sha, size := item.artifact, item.sourcePath, item.temporary, item.sha, item.size
	if err := d.Plans.FinalizeArtifact(ctx, a.ID, size, sha); err != nil {
		return err
	}
	a.SHA256 = sha
	f, openErr := os.Open(sourcePath)
	if openErr != nil {
		return openErr
	}
	loc, appendErr := w.Append(ctx, domain.PackEntry{Artifact: a}, f)
	closeErr := f.Close()
	if appendErr != nil {
		return appendErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := d.Plans.SetArtifactPackLocation(ctx, a.ID, loc); err != nil {
		return err
	}
	if removeSource {
		if err := os.Remove(sourcePath); err != nil {
			return err
		}
	}
	return d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadVerified, Downloaded: size})
}
