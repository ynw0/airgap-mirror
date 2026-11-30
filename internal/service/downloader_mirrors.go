package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

type mirrorFailure struct {
	cause error
	retry bool
	reset bool
}

func (e *mirrorFailure) Error() string { return e.cause.Error() }
func (e *mirrorFailure) Unwrap() error { return e.cause }

func mirrorURLs(a domain.Artifact, policy domain.DownloadPolicy) []string {
	addresses := []string{a.UpstreamURL}
	relative := a.LogicalPath
	primary, primaryErr := url.Parse(policy.PrimaryRoot)
	origin, originErr := url.Parse(a.UpstreamURL)
	if primaryErr == nil && originErr == nil && primary.Host == origin.Host && primary.Scheme == origin.Scheme {
		prefix := strings.TrimRight(primary.Path, "/") + "/"
		if p, ok := strings.CutPrefix(origin.Path, prefix); ok && p != "" {
			relative = p
		}
	}
	// 清单引用外部 CDN 时，备用镜像按软件库内的文件路径访问。
	for _, root := range policy.Mirrors {
		u, err := url.Parse(root)
		if err != nil {
			continue
		}
		u.Path = path.Join(u.Path, relative)
		u.RawPath = ""
		candidate := u.String()
		if candidate != a.UpstreamURL {
			addresses = append(addresses, candidate)
		}
	}
	return addresses
}

func (d Downloader) resetPartial(ctx context.Context, id, tmp string) (domain.DownloadEntryProgress, error) {
	st := domain.DownloadEntryProgress{EntryID: id, Status: domain.DownloadDownloading}
	if err := os.Truncate(tmp, 0); err != nil && !os.IsNotExist(err) {
		return st, err
	}
	return st, d.Progress.MarkEntryState(ctx, st)
}

func (d Downloader) fetchFromMirrors(ctx context.Context, a domain.Artifact, tmp string, st domain.DownloadEntryProgress) (string, int64, error) {
	var failures []string
	for _, address := range mirrorURLs(a, d.Policy) {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		if (st.UpstreamURL != "" && st.UpstreamURL != address) || a.UpstreamURL != address {
			var err error
			st, err = d.resetPartial(ctx, a.ID, tmp)
			if err != nil {
				return "", 0, err
			}
		}
		a.UpstreamURL = address
		for attempt := 0; ; attempt++ {
			sha, size, err := d.fetchArtifact(ctx, a, tmp, st)
			if err == nil {
				return sha, size, nil
			}
			if ctx.Err() != nil {
				return "", size, ctx.Err()
			}
			var remote *mirrorFailure
			if !errors.As(err, &remote) {
				return "", size, err
			}
			if remote.reset {
				st, err = d.resetPartial(ctx, a.ID, tmp)
				if err != nil {
					return "", 0, err
				}
			}
			if attempt >= d.Policy.Retries || (!remote.retry && !errors.Is(remote, errResumeRejected)) {
				failures = append(failures, fmt.Sprintf("%s · %v", address, remote))
				break
			}
			if !remote.reset {
				st, err = d.Progress.EntryState(ctx, a.ID)
				if err != nil {
					return "", size, err
				}
			}
			select {
			case <-ctx.Done():
				return "", size, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * time.Second):
			}
		}
	}
	return "", 0, fmt.Errorf("所有下载地址均失败：%s", strings.Join(failures, "\n"))
}
