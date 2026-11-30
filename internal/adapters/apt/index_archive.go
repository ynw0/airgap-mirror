package apt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/adapters/common"
	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

// Release 会声明未压缩索引的摘要，镜像可能只提供它的压缩文件。
func indexArchives(entries []releaseEntry) map[string]releaseEntry {
	archives := make(map[string]releaseEntry)
	for _, entry := range entries {
		if compressionRank(entry.Path) == 1 {
			continue
		}
		name := strings.TrimSuffix(entry.Path, path.Ext(entry.Path))
		if compressionRank(entry.Path) > compressionRank(archives[name].Path) {
			archives[name] = entry
		}
	}
	return archives
}

func (a *Adapter) expandIndex(ctx context.Context, req ports.AnalyzeRequest, epochID, base string, expanded, archive releaseEntry) (string, error) {
	logical := path.Join(base, expanded.Path)
	if req.Generated == nil || expanded.Size == math.MaxInt64 || archive.Size == math.MaxInt64 {
		return "", fmt.Errorf("无法生成 APT 索引 %s: %w", logical, domain.ErrInvalid)
	}
	resp, err := common.Do(ctx, a.Client, http.MethodGet, joinURL(req.Source.UpstreamURL, base, archive.Path), "")
	if err != nil {
		return "", fmt.Errorf("读取 APT 压缩索引 %s: %w", archive.Path, err)
	}
	defer resp.Body.Close()

	hash := sha256.New()
	raw := &io.LimitedReader{R: resp.Body, N: archive.Size + 1}
	compressed := io.TeeReader(raw, hash)
	decoded, closeDecoder, err := decompressor(archive.Path, compressed)
	if err != nil {
		return "", fmt.Errorf("解压 APT 索引 %s: %w", archive.Path, err)
	}
	if closeDecoder != nil {
		defer closeDecoder.Close()
	}
	local, digest, size, err := req.Generated.Put(ctx, epochID, logical, io.LimitReader(decoded, expanded.Size+1))
	if err != nil {
		return "", fmt.Errorf("生成 APT 索引 %s: %w", logical, err)
	}
	if size != expanded.Size || digest != expanded.SHA256 {
		return "", fmt.Errorf("APT 索引 %s 与签名清单不一致: %w", logical, domain.ErrConflict)
	}
	if _, err = io.Copy(io.Discard, compressed); err != nil {
		return "", fmt.Errorf("读取 APT 压缩索引 %s: %w", archive.Path, err)
	}
	if raw.N != 1 || hex.EncodeToString(hash.Sum(nil)) != archive.SHA256 {
		return "", fmt.Errorf("APT 压缩索引 %s 与签名清单不一致: %w", archive.Path, domain.ErrConflict)
	}
	return local, nil
}
