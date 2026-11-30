package client

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/domain"
	storesqlite "github.com/ynw0/airgap-mirror/internal/storage/sqlite"
)

type downloadPlanSink struct {
	*storesqlite.ClientStore
	policy domain.DownloadPolicy
}

func (s downloadPlanSink) Begin(ctx context.Context, epoch domain.Epoch, capsuleID string) error {
	return s.BeginWithDownloadPolicy(ctx, epoch, capsuleID, s.policy)
}

func downloadPolicy(primary string, opts AnalyzeOptions) (domain.DownloadPolicy, error) {
	policy := domain.DownloadPolicy{PrimaryRoot: primary, TimeoutSeconds: domain.DefaultDownloadTimeoutSeconds, Retries: domain.DefaultDownloadRetries}
	if opts.TimeoutSeconds != 0 {
		policy.TimeoutSeconds = opts.TimeoutSeconds
	}
	if opts.Retries != nil {
		policy.Retries = *opts.Retries
	}
	if policy.TimeoutSeconds < 1 || policy.TimeoutSeconds > 600 || policy.Retries < 0 || policy.Retries > 10 {
		return policy, fmt.Errorf("超时须为 1–600 秒，重试次数须为 0–10: %w", domain.ErrInvalid)
	}
	seen := map[string]bool{strings.TrimRight(primary, "/"): true}
	for _, raw := range opts.MirrorURLs {
		raw = strings.TrimRight(strings.TrimSpace(raw), "/")
		u, err := url.ParseRequestURI(raw)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") {
			return policy, fmt.Errorf("备用镜像须填写不带参数的 HTTP(S) 文件根地址: %w", domain.ErrInvalid)
		}
		if !seen[raw] {
			seen[raw] = true
			policy.Mirrors = append(policy.Mirrors, raw)
		}
	}
	return policy, nil
}
