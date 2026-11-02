// 磁盘上已经有的 Conda、Gradle、Jenkins 目录。只登记和统计，不从互联网重下。
package localfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/ynw0/airgap-mirror/internal/adapters/common"
	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/integrity"
	"github.com/ynw0/airgap-mirror/internal/pack"
	"github.com/ynw0/airgap-mirror/internal/ports"
)

// Spec 区分三种只读本地目录。
type Spec struct {
	Type     domain.SourceType
	Provider string
}

// Adapter 按磁盘文件提供 Conda、Gradle 或 Jenkins。
type Adapter struct {
	spec   Spec
	Client *http.Client
}

func NewConda(client *http.Client) *Adapter {
	return &Adapter{spec: Spec{Type: domain.SourceConda, Provider: "conda"}, Client: client}
}

func NewGradle(client *http.Client) *Adapter {
	return &Adapter{spec: Spec{Type: domain.SourceGradle, Provider: "gradle"}, Client: client}
}

func NewJenkins(client *http.Client) *Adapter {
	return &Adapter{spec: Spec{Type: domain.SourceJenkins, Provider: "jenkins"}, Client: client}
}

func (a *Adapter) Type() domain.SourceType { return a.spec.Type }
func (a *Adapter) Provider() string        { return a.spec.Provider }

type fileConfig struct {
	InventoryMode string   `json:"inventoryMode"`
	Channels      []string `json:"channels"`
	Entry         string   `json:"entry"`
}

func parseConfig(source domain.Source) (fileConfig, error) {
	var cfg fileConfig
	if err := json.Unmarshal(source.ConfigJSON, &cfg); err != nil {
		return cfg, fmt.Errorf("配置读不出来: %w", domain.ErrInvalid)
	}
	if cfg.InventoryMode != "filesystem" {
		return cfg, fmt.Errorf("必须使用磁盘上已有的文件: %w", domain.ErrInvalid)
	}
	for _, channel := range cfg.Channels {
		if err := relativePath(channel); err != nil {
			return cfg, fmt.Errorf("conda 频道 %s: %w", channel, err)
		}
	}
	if cfg.Entry != "" {
		if err := relativePath(cfg.Entry); err != nil {
			return cfg, fmt.Errorf("入口文件 %s: %w", cfg.Entry, err)
		}
	}
	return cfg, nil
}

func relativePath(value string) error {
	value = strings.TrimSpace(value)
	if value == "." || value == "" {
		return nil
	}
	slash := filepath.ToSlash(value)
	if filepath.IsAbs(value) || strings.Contains(slash, "..") || strings.HasPrefix(slash, "/") {
		return fmt.Errorf("必须是目录里的相对路径: %w", domain.ErrInvalid)
	}
	return nil
}

func (a *Adapter) ValidateConfig(ctx context.Context, source domain.Source) error {
	_ = ctx
	if source.Type != a.spec.Type || source.Provider != a.spec.Provider {
		return fmt.Errorf("源类型必须是 %s/%s: %w", a.spec.Type, a.spec.Provider, domain.ErrInvalid)
	}
	for _, raw := range []string{source.UpstreamURL, source.PublicURL} {
		parsed, err := url.ParseRequestURI(raw)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("地址必须是 http 或 https: %w", domain.ErrInvalid)
		}
	}
	if strings.TrimSpace(source.RootPath) == "" || !filepath.IsAbs(source.RootPath) {
		return fmt.Errorf("目录必须是绝对路径: %w", domain.ErrInvalid)
	}
	_, err := parseConfig(source)
	return err
}

func (a *Adapter) Probe(context.Context, domain.Source) (domain.UpstreamState, error) {
	return domain.UpstreamState{}, fmt.Errorf("这个仓库只用磁盘上已有的文件，不用查看网上版本: %w", domain.ErrInvalid)
}

func (a *Adapter) Analyze(context.Context, ports.AnalyzeRequest, ports.PlanSink) (domain.EpochPlan, error) {
	return domain.EpochPlan{}, fmt.Errorf("这个仓库只用磁盘上已有的文件，不能从网上下载: %w", domain.ErrInvalid)
}

func (a *Adapter) MaterializeMetadata(context.Context, ports.MetadataRequest) ([]domain.GeneratedFile, error) {
	return nil, fmt.Errorf("这个仓库只用磁盘上已有的文件: %w", domain.ErrInvalid)
}

func (a *Adapter) ValidatePublish(context.Context, ports.PublishValidationRequest) error {
	return fmt.Errorf("这个仓库只用磁盘上已有的文件: %w", domain.ErrInvalid)
}

func (a *Adapter) Inventory(ctx context.Context, req ports.InventoryRequest, sink ports.CatalogBuildSink) (domain.CatalogStats, error) {
	stats := domain.CatalogStats{SourceID: req.Source.ID}
	if err := a.ValidateConfig(ctx, req.Source); err != nil {
		return stats, err
	}
	repo, err := common.OpenLocalRepository(req.Source.RootPath)
	if err != nil {
		return stats, err
	}
	var scannedObjects, scannedBytes int64
	report := func(force bool) error {
		if req.Report == nil || (!force && scannedObjects%4096 != 0) {
			return nil
		}
		return req.Report(ports.InventoryProgress{ScannedObjects: scannedObjects, ScannedBytes: scannedBytes})
	}
	err = filepath.WalkDir(repo.Root, func(filePath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if filePath == repo.Root {
			return nil
		}
		rel, err := filepath.Rel(repo.Root, filePath)
		if err != nil {
			return err
		}
		logical := filepath.ToSlash(rel)
		if pack.IsStagingLogical(logical) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		resolved, info, err := repo.Resolve(logical)
		if err != nil {
			return fmt.Errorf("统计 %s: %w", logical, err)
		}
		sha, reused, err := reusedSHA(ctx, req.Current, req.Source.ID, logical, info.Size())
		if err != nil {
			return err
		}
		if !reused {
			sha, _, err = integrity.VerifyFile(resolved, "")
			if err != nil {
				return fmt.Errorf("计算 %s 的校验值: %w", logical, err)
			}
		}
		if err = sink.Put(ctx, domain.CatalogEntry{SourceID: req.Source.ID, LogicalPath: logical, Size: info.Size(), SHA256: sha, UpdatedAt: info.ModTime()}); err != nil {
			return err
		}
		scannedObjects++
		scannedBytes += info.Size()
		return report(false)
	})
	if err != nil {
		return stats, err
	}
	if err = report(true); err != nil {
		return stats, err
	}
	return sink.Stats(ctx)
}

func reusedSHA(ctx context.Context, current ports.CatalogStore, sourceID, logical string, size int64) (string, bool, error) {
	if current == nil {
		return "", false, nil
	}
	entry, err := current.Get(ctx, sourceID, logical)
	if errors.Is(err, domain.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if entry.Size != size || len(entry.SHA256) != 64 {
		return "", false, nil
	}
	return strings.ToLower(entry.SHA256), true, nil
}

var _ ports.InventoryAdapter = (*Adapter)(nil)
var _ ports.SourceAdapter = (*Adapter)(nil)
