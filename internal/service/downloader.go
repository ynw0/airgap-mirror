package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/integrity"
	"github.com/ynw0/airgap-mirror/internal/pack"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

type Downloader struct {
	Plans         ports.PlanStore
	Exec          ports.TransferExecutionStore
	Progress      ports.DownloadProgressStore
	Fetcher       ports.ArtifactFetcher
	Concurrency   int
	ProgressEvery int64
	Policy        domain.DownloadPolicy
}

func (d Downloader) DownloadBatch(ctx context.Context, bid, out string) error {
	ps, e := d.Exec.ListPacks(ctx, bid)
	if e != nil {
		return e
	}
	n := d.Concurrency
	if n <= 0 {
		n = 4
	}
	jobs := make(chan domain.Pack)
	errs := make(chan error, 1)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				if x := d.downloadPack(ctx, p, out); x != nil {
					select {
					case errs <- x:
						cancel()
					default:
					}
					return
				}
			}
		}()
	}
loop:
	for _, p := range ps {
		select {
		case jobs <- p:
		case <-ctx.Done():
			break loop
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case x := <-errs:
		return x
	default:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
}
func (d Downloader) downloadPack(ctx context.Context, p domain.Pack, out string) error {
	dir := filepath.Join(out, "packs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	pth := filepath.Join(dir, fmt.Sprintf("%06d.agp", p.Sequence))
	h := domain.PackHeader{PackID: p.ID, EpochID: p.EpochID, BatchID: p.BatchID}
	var w *pack.Writer
	var err error
	existed := false
	if _, statErr := os.Stat(pth); statErr == nil {
		existed = true
		w, err = pack.Resume(pth, h)
	} else if os.IsNotExist(statErr) {
		w, err = pack.Create(pth, h)
	} else {
		return statErr
	}
	if err != nil {
		return err
	}

	var existing *pack.Reader
	if existed {
		existing, err = pack.Open(pth)
		if err != nil {
			_ = w.Close()
			return err
		}
		defer existing.Close()
	}
	existingDone := !existed

	err = d.Exec.WalkPackArtifacts(ctx, p.ID, func(a domain.Artifact) error {
		st, stateErr := d.Progress.EntryState(ctx, a.ID)
		if stateErr != nil && stateErr != domain.ErrNotFound {
			return stateErr
		}

		if !existingDone {
			rec, body, readErr := existing.Next(ctx)
			if readErr == io.EOF {
				existingDone = true
			} else if readErr != nil {
				return readErr
			} else {
				if rec.EntryID != a.ID || rec.LogicalPath != a.LogicalPath || rec.ContentLength != a.Size || (a.SHA256 != "" && rec.SHA256 != strings.ToLower(a.SHA256)) {
					return fmt.Errorf("pack/database resume prefix mismatch for artifact %s: %w", a.ID, domain.ErrConflict)
				}
				if st.Status == domain.DownloadVerified {
					return nil
				}
				hash := sha256.New()
				n, copyErr := io.Copy(hash, body)
				if copyErr != nil {
					return copyErr
				}
				if n != rec.ContentLength || hex.EncodeToString(hash.Sum(nil)) != rec.SHA256 {
					return fmt.Errorf("existing pack record integrity mismatch for artifact %s: %w", a.ID, domain.ErrConflict)
				}
				if st.Status != domain.DownloadVerified {
					if err := d.Plans.FinalizeArtifact(ctx, a.ID, rec.ContentLength, rec.SHA256); err != nil {
						return err
					}
					if err := d.Plans.SetArtifactPackLocation(ctx, a.ID, domain.PackLocation{PackID: p.ID, Offset: rec.Offset, RecordLength: rec.RecordLength}); err != nil {
						return err
					}
					if err := d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadVerified, Downloaded: rec.ContentLength}); err != nil {
						return err
					}
				}
				return nil
			}
		}

		if st.Status == domain.DownloadVerified {
			return fmt.Errorf("database marks artifact %s VERIFIED but pack has no matching record: %w", a.ID, domain.ErrConflict)
		}
		if a.Operation == domain.ArtifactDelete {
			if !a.Metadata || a.Size != 0 || a.SHA256 == "" || a.LocalSourcePath != "" || a.UpstreamURL != "" {
				return fmt.Errorf("invalid metadata tombstone %s: %w", a.ID, domain.ErrInvalid)
			}
			loc, appendErr := w.Append(ctx, domain.PackEntry{Artifact: a}, strings.NewReader(""))
			if appendErr != nil {
				return appendErr
			}
			if err := d.Plans.SetArtifactPackLocation(ctx, a.ID, loc); err != nil {
				return err
			}
			return d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadVerified, Downloaded: 0})
		}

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
		if materializeErr = d.Plans.FinalizeArtifact(ctx, a.ID, size, sha); materializeErr != nil {
			return materializeErr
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
			if err := os.Remove(tmp); err != nil {
				return err
			}
		}
		return d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadVerified, Downloaded: size})
	})
	if err != nil {
		_ = w.Close()
		return err
	}
	if existing != nil && !existingDone {
		if rec, body, readErr := existing.Next(ctx); readErr == nil {
			_, _ = io.Copy(io.Discard, body)
			return fmt.Errorf("pack contains undeclared trailing entry %s: %w", rec.EntryID, domain.ErrConflict)
		} else if readErr != io.EOF {
			return readErr
		}
	}
	if err = w.Close(); err != nil {
		return err
	}
	sha, size, err := pack.FileSHA256(pth)
	if err != nil {
		return err
	}
	p.FilePath = pth
	p.Size = size
	p.SHA256 = sha
	p.Status = domain.PackReady
	return d.Exec.UpdatePack(ctx, p)
}

func (d Downloader) downloadArtifact(ctx context.Context, a domain.Artifact, tmp string, st domain.DownloadEntryProgress) (string, int64, error) {
	if st.Downloaded < 0 {
		return "", 0, fmt.Errorf("negative download checkpoint: %w", domain.ErrConflict)
	}
	var off int64
	if info, statErr := os.Stat(tmp); statErr == nil {
		if !info.Mode().IsRegular() {
			return "", 0, fmt.Errorf("partial download is not a regular file: %w", domain.ErrInvalid)
		}
		off = info.Size()
	} else if !os.IsNotExist(statErr) {
		return "", 0, statErr
	}
	// A crash can leave more file bytes than the last persisted checkpoint.
	// Discard the uncommitted tail; never resume from an unrecorded offset.
	if off > st.Downloaded {
		if err := os.Truncate(tmp, st.Downloaded); err != nil {
			return "", 0, err
		}
		off = st.Downloaded
	} else if off < st.Downloaded {
		// The checkpoint is ahead of the on-disk file (e.g. power loss).
		// Restart safely rather than pretending that missing bytes exist.
		if off > 0 {
			if err := os.Truncate(tmp, 0); err != nil {
				return "", 0, err
			}
		}
		off = 0
	}
	if a.Size > 0 && off == a.Size {
		sha, size, e := verifyFile(tmp, a.UpstreamIntegrity)
		if e == nil && size == a.Size && (a.SHA256 == "" || sha == strings.ToLower(a.SHA256)) {
			return sha, size, nil
		}
		if st, e = d.resetPartial(ctx, a.ID, tmp); e != nil {
			return "", 0, e
		}
	}
	return d.fetchFromMirrors(ctx, a, tmp, st)
}

func (d Downloader) fetchArtifact(ctx context.Context, a domain.Artifact, tmp string, st domain.DownloadEntryProgress) (string, int64, error) {
	var off int64
	if info, e := os.Stat(tmp); e == nil {
		off = info.Size()
	} else if !os.IsNotExist(e) {
		return "", 0, e
	}
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	r, e := d.Fetcher.Open(ctx, ports.FetchRequest{URL: a.UpstreamURL, Offset: off, ETag: st.ETag, LastModified: st.LastModified})
	if e != nil {
		return "", off, &mirrorFailure{cause: e, retry: transientFetchErr(e), reset: errors.Is(e, errResumeRejected)}
	}
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		return "", off, &mirrorFailure{cause: fmt.Errorf("HTTP %d", r.StatusCode), retry: r.StatusCode == http.StatusTooManyRequests || r.StatusCode == http.StatusRequestTimeout || r.StatusCode >= 500}
	}
	buf := make([]byte, 4<<20)
	written := off
	step := d.ProgressEvery
	if step <= 0 {
		step = 64 << 20
	}
	next := written + step
	persist := func() error {
		if e := f.Sync(); e != nil {
			return e
		}
		return d.Progress.MarkEntryState(ctx, domain.DownloadEntryProgress{EntryID: a.ID, Status: domain.DownloadDownloading, Downloaded: written, ETag: r.ETag, LastModified: r.LastModified, UpstreamURL: a.UpstreamURL})
	}
	for {
		n, x := r.Body.Read(buf)
		if n > 0 {
			if _, e = f.Write(buf[:n]); e != nil {
				return "", written, e
			}
			written += int64(n)
			if written >= next {
				// Persist the file before claiming that this offset is recoverable.
				if e = persist(); e != nil {
					return "", written, e
				}
				next = written + step
			}
		}
		if x == io.EOF {
			break
		}
		if x != nil {
			if written > off && ctx.Err() == nil {
				if e = persist(); e != nil {
					return "", written, e
				}
			}
			return "", written, &mirrorFailure{cause: x, retry: transientFetchErr(x)}
		}
	}
	if (a.Size > 0 || d.Policy.TimeoutSeconds != 0) && written != a.Size {
		return "", written, &mirrorFailure{cause: fmt.Errorf("文件大小不符（需要 %d 字节，收到 %d 字节）", a.Size, written), reset: true}
	}
	sha, _, e := verifyFile(tmp, a.UpstreamIntegrity)
	if e != nil {
		if errors.Is(e, integrity.ErrUpstreamMismatch) {
			return "", written, &mirrorFailure{cause: e, reset: true}
		}
		return "", written, e
	}
	if a.SHA256 != "" && sha != strings.ToLower(a.SHA256) {
		return "", written, &mirrorFailure{cause: errors.New("SHA-256 校验失败"), reset: true}
	}
	return sha, written, nil
}

func transientFetchErr(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	s := strings.ToLower(err.Error())
	for _, p := range []string{
		"tls: bad record mac",
		"connection reset",
		"connection refused",
		"forcibly closed",
		"unexpected eof",
		"i/o timeout",
		"broken pipe",
		"use of closed network connection",
		"http2:",
	} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}
func verifyFile(path, upstreamIntegrity string) (string, int64, error) {
	return integrity.VerifyFile(path, upstreamIntegrity)
}
