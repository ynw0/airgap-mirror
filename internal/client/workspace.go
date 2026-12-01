package client

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ynw0/airgap-mirror/internal/adapters/common"
	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
	"github.com/ynw0/airgap-mirror/internal/service"
	storesqlite "github.com/ynw0/airgap-mirror/internal/storage/sqlite"
)

const (
	DefaultBatchBytes int64 = 2 * 1024 * 1024 * 1024 * 1024
	DefaultPackBytes  int64 = 32 * 1024 * 1024 * 1024
	maxBatchJSON            = 8 << 20
)

type Workspace struct {
	Root       string
	DB         *sql.DB
	Store      *storesqlite.ClientStore
	Registry   ports.AdapterRegistry
	HTTP       *http.Client
	customHTTP bool
}

type AnalyzeOptions struct {
	UpstreamURL     string   `json:"upstreamUrl"`
	IndexURL        string   `json:"indexUrl"`
	MaxBatchBytes   int64    `json:"maxBatchBytes"`
	TargetPackBytes int64    `json:"targetPackBytes"`
	PageSize        int      `json:"pageSize"`
	MirrorURLs      []string `json:"mirrorUrls"`
	TimeoutSeconds  int      `json:"timeoutSeconds"`
	Retries         *int     `json:"retries"`
}

type SyncPlan struct {
	CapsuleID string             `json:"capsuleId"`
	Source    domain.Source      `json:"source"`
	State     domain.SourceState `json:"state"`
	Plan      domain.EpochPlan   `json:"plan"`
	Batches   []domain.Batch     `json:"batches"`
	NoChanges bool               `json:"noChanges"`
}

type DownloadOptions struct {
	DestinationRoot string `json:"destinationRoot"`
	Concurrency     int    `json:"concurrency"`
}

type BatchBundle struct {
	Batch      domain.Batch           `json:"batch"`
	Descriptor domain.BatchDescriptor `json:"descriptor"`
	Path       string                 `json:"path"`
}

func OpenWorkspace(ctx context.Context, root string, httpClient *http.Client) (*Workspace, error) {
	if root == "" {
		return nil, fmt.Errorf("必须指定工作目录: %w", domain.ErrInvalid)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(abs, 0755); err != nil {
		return nil, err
	}
	customHTTP := httpClient != nil
	if httpClient == nil {
		httpClient = common.NewHTTPClient()
	}
	// busy_timeout 写在 DSN 上，连接池里每条连接都会带上。
	// 下载 goroutine 只在写进度时碰库，单连接即可，避免 Windows 上多连接 SQLITE_BUSY。
	db, err := sql.Open("sqlite", filepath.Join(abs, "client.sqlite")+"?_pragma=busy_timeout(60000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = storesqlite.InitClient(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	registry, err := service.NewDefaultRegistry(httpClient)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Workspace{Root: abs, DB: db, Store: storesqlite.NewClientStore(db), Registry: registry, HTTP: httpClient, customHTTP: customHTTP}, nil
}

func (w *Workspace) Close() error {
	if w == nil || w.DB == nil {
		return nil
	}
	return w.DB.Close()
}

func (w *Workspace) ImportCapsule(ctx context.Context, capsulePath string) (ImportedCapsule, error) {
	archive, err := openCapsuleArchive(capsulePath)
	if err != nil {
		return ImportedCapsule{}, err
	}
	defer archive.Close()
	existing, err := w.LoadCapsule(ctx, archive.state.ID)
	if err == nil {
		// 手动重新打开时核对清单和账本，沿用同一状态文件的下载记录。
		selected, err := json.Marshal(archive.state)
		if err != nil {
			return ImportedCapsule{}, err
		}
		saved, err := json.Marshal(existing.Capsule)
		if err != nil {
			return ImportedCapsule{}, err
		}
		if !bytes.Equal(selected, saved) {
			return ImportedCapsule{}, fmt.Errorf("状态文件编号相同但内容不同: %w", domain.ErrConflict)
		}
		for _, cat := range archive.catalogs {
			if err := ctx.Err(); err != nil {
				return ImportedCapsule{}, err
			}
			if err := copyCheckedCatalog(archive.files[cat.File], cat, io.Discard); err != nil {
				return ImportedCapsule{}, err
			}
		}
		return existing, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return ImportedCapsule{}, err
	}
	imported, err := archive.extract(ctx, w.Root)
	if err != nil {
		return ImportedCapsule{}, err
	}
	if err = w.Store.StoreCapsule(ctx, imported.Capsule, imported.Root, imported.CatalogPaths); err != nil {
		_ = os.RemoveAll(imported.Root)
		return ImportedCapsule{}, err
	}
	return imported, nil
}

func (w *Workspace) LoadCapsule(ctx context.Context, capsuleID string) (ImportedCapsule, error) {
	cap, root, catalogs, err := w.Store.LoadCapsule(ctx, capsuleID)
	if err != nil {
		return ImportedCapsule{}, err
	}
	return ImportedCapsule{Capsule: cap, Root: root, CatalogPaths: catalogs}, nil
}

func (w *Workspace) ListCapsules(ctx context.Context) ([]domain.StateCapsule, error) {
	return w.Store.ListCapsules(ctx)
}

// onlineSource applies download settings only to a copy of the exported source.
func onlineSource(source domain.Source, upstreamURL, indexURL string) (domain.Source, error) {
	upstreamURL = strings.TrimSpace(upstreamURL)
	indexURL = strings.TrimSpace(indexURL)
	valid := func(raw string) bool {
		u, err := url.ParseRequestURI(raw)
		return err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.Fragment == ""
	}
	if upstreamURL != "" {
		if !valid(upstreamURL) {
			return source, fmt.Errorf("请输入有效的公网下载地址（HTTP 或 HTTPS）: %w", domain.ErrInvalid)
		}
		source.UpstreamURL = upstreamURL
	}
	if !valid(source.UpstreamURL) {
		return source, fmt.Errorf("请先选择或填写公网下载地址: %w", domain.ErrInvalid)
	}
	if source.Type == domain.SourceMaven && source.Provider == "maven-generic" {
		var config map[string]json.RawMessage
		if err := json.Unmarshal(source.ConfigJSON, &config); err != nil {
			return source, err
		}
		if indexURL == "" {
			_ = json.Unmarshal(config["indexUrl"], &indexURL)
		}
		if !valid(indexURL) {
			return source, fmt.Errorf("请先填写有效的公网仓库文件清单地址: %w", domain.ErrInvalid)
		}
		if config == nil {
			config = make(map[string]json.RawMessage)
		}
		config["indexUrl"], _ = json.Marshal(indexURL)
		var err error
		source.ConfigJSON, err = json.Marshal(config)
		if err != nil {
			return source, err
		}
	}
	return source, nil
}

func (w *Workspace) ProbeSource(ctx context.Context, capsuleID, sourceID string) (domain.UpstreamState, error) {
	return w.ProbeSourceAt(ctx, capsuleID, sourceID, "", "")
}

func (w *Workspace) ProbeSourceAt(ctx context.Context, capsuleID, sourceID, upstreamURL, indexURL string) (domain.UpstreamState, error) {
	cap, err := w.LoadCapsule(ctx, capsuleID)
	if err != nil {
		return domain.UpstreamState{}, err
	}
	source, _, _, err := cap.Source(sourceID)
	if err != nil {
		return domain.UpstreamState{}, err
	}
	if !source.Enabled {
		return domain.UpstreamState{}, fmt.Errorf("源 %s 已停用: %w", sourceID, domain.ErrInvalid)
	}
	adapter, err := w.Registry.Get(source.Type, source.Provider)
	if err != nil {
		return domain.UpstreamState{}, err
	}
	source, err = onlineSource(source, upstreamURL, indexURL)
	if err != nil {
		return domain.UpstreamState{}, err
	}
	return adapter.Probe(ctx, source)
}

func normalizeAnalyzeOptions(opts AnalyzeOptions) AnalyzeOptions {
	if opts.MaxBatchBytes <= 0 {
		opts.MaxBatchBytes = DefaultBatchBytes
	}
	if opts.TargetPackBytes <= 0 {
		opts.TargetPackBytes = DefaultPackBytes
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 1000
	}
	return opts
}

func (w *Workspace) AnalyzeSource(ctx context.Context, capsuleID, sourceID string, opts AnalyzeOptions) (SyncPlan, error) {
	var out SyncPlan
	cap, err := w.LoadCapsule(ctx, capsuleID)
	if err != nil {
		return out, fmt.Errorf("无法读取状态文件: %w", err)
	}
	source, state, catalogPath, err := cap.Source(sourceID)
	if err != nil {
		return out, err
	}
	source, err = onlineSource(source, opts.UpstreamURL, opts.IndexURL)
	if err != nil {
		return out, err
	}
	out.CapsuleID, out.Source, out.State = capsuleID, source, state
	if !source.Enabled {
		return out, fmt.Errorf("源 %s 已停用: %w", sourceID, domain.ErrInvalid)
	}
	if state.ActiveEpochID != "" {
		return out, fmt.Errorf("源 %s 已有进行中的服务端同步 %s: %w", sourceID, state.ActiveEpochID, domain.ErrConflict)
	}
	if existing, findErr := w.Store.FindOpenEpoch(ctx, capsuleID, sourceID); findErr == nil {
		return out, fmt.Errorf("源 %s 已有本机同步 %s，状态 %s: %w", sourceID, existing.ID, existing.Status, domain.ErrConflict)
	} else if !errors.Is(findErr, domain.ErrNotFound) {
		return out, findErr
	}
	catalogDB, catalog, err := storesqlite.OpenCatalogSnapshot(catalogPath)
	if err != nil {
		return out, fmt.Errorf("无法打开状态文件中的仓库文件账本: %w", err)
	}
	defer catalogDB.Close()
	if err = catalog.ValidateSource(ctx, sourceID); err != nil {
		return out, fmt.Errorf("状态文件中的仓库文件账本校验失败: %w", err)
	}
	adapter, err := w.Registry.Get(source.Type, source.Provider)
	if err != nil {
		return out, err
	}
	policy, err := downloadPolicy(source.UpstreamURL, opts)
	if err != nil {
		return out, err
	}
	plan, err := adapter.Analyze(ctx, ports.AnalyzeRequest{
		CapsuleID: capsuleID,
		Source:    source,
		Base:      state.LiveCursor,
		Workset:   w.Store,
		Catalog:   catalog,
		Generated: service.GeneratedStore{Root: filepath.Join(w.Root, "generated")},
	}, downloadPlanSink{ClientStore: w.Store, policy: policy})
	if err != nil {
		return out, fmt.Errorf("分析软件源 %s 的更新失败: %w", source.Name, err)
	}
	if plan.Epoch.ID == "" || plan.Epoch.SourceID != sourceID || !plan.Epoch.BaseCursor.Equal(state.LiveCursor) {
		return out, fmt.Errorf("adapter returned inconsistent epoch identity/base cursor: %w", domain.ErrConflict)
	}
	if plan.ArtifactCount != plan.Epoch.TotalObjects || plan.PublishUnitCount != plan.Epoch.PublishUnitCount {
		return out, fmt.Errorf("adapter epoch summary differs from persisted plan summary: %w", domain.ErrConflict)
	}
	out.Plan = plan
	if plan.ArtifactCount == 0 && plan.Epoch.TargetCursor.Equal(plan.Epoch.BaseCursor) {
		// The adapter has already persisted the PLANNED epoch. Close it locally,
		// otherwise the next analysis of this capsule is blocked indefinitely.
		if err = w.Store.CompleteNoopEpoch(ctx, plan.Epoch.ID); err != nil {
			return out, err
		}
		plan.Epoch.Status = domain.EpochComplete
		out.Plan = plan
		out.NoChanges = true
		return out, nil
	}
	opts = normalizeAnalyzeOptions(opts)
	epoch, err := (service.BatchPlanner{
		Plans:           w.Store,
		Transfers:       w.Store,
		MaxBatchBytes:   opts.MaxBatchBytes,
		TargetPackBytes: opts.TargetPackBytes,
		PageSize:        opts.PageSize,
	}).Plan(ctx, plan.Epoch)
	if err != nil {
		return out, fmt.Errorf("生成下载批次失败: %w", err)
	}
	plan.Epoch = epoch
	out.Plan = plan
	out.Batches, err = w.Store.ListBatches(ctx, epoch.ID)
	return out, err
}

// CancelLocalEpoch 结束尚未进入内网导入的下载任务。
func (w *Workspace) CancelLocalEpoch(ctx context.Context, epochID string) error {
	epoch, err := w.Store.GetEpoch(ctx, epochID)
	if err != nil {
		return err
	}
	if epoch.Status != domain.EpochPlanned && epoch.Status != domain.EpochDownloading && epoch.Status != domain.EpochTransferring {
		return fmt.Errorf("只能取消尚未进入导入流程的任务: %w", domain.ErrConflict)
	}
	batches, err := w.Store.ListBatches(ctx, epochID)
	if err != nil {
		return err
	}
	for _, batch := range batches {
		if batch.Status == domain.BatchTransferring || batch.Status == domain.BatchImported {
			return fmt.Errorf("任务已开始向服务器导入，请先完成导入: %w", domain.ErrConflict)
		}
	}
	epoch.Status = domain.EpochCancelled
	epoch.ErrorText = "已取消"
	return w.Store.UpdateEpoch(ctx, epoch)
}

func (w *Workspace) DeleteLocalEpoch(ctx context.Context, epochID string) error {
	epoch, err := w.Store.GetEpoch(ctx, epochID)
	if err != nil {
		return err
	}
	if epoch.Status == domain.EpochPlanned || epoch.Status == domain.EpochDownloading {
		return fmt.Errorf("请先取消未完成的下载任务: %w", domain.ErrConflict)
	}
	return w.Store.DeleteLocalEpoch(ctx, epochID)
}

func (w *Workspace) ResumeEpoch(ctx context.Context, epochID string) (domain.Epoch, []domain.Batch, error) {
	epoch, err := w.Store.GetEpoch(ctx, epochID)
	if err != nil {
		return domain.Epoch{}, nil, err
	}
	batches, err := w.Store.ListBatches(ctx, epochID)
	return epoch, batches, err
}

func bundleDirectory(destinationRoot string, batch domain.Batch) (string, error) {
	if destinationRoot == "" {
		return "", fmt.Errorf("必须指定下载目录: %w", domain.ErrInvalid)
	}
	root, err := filepath.Abs(destinationRoot)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	return filepath.Join(root, fmt.Sprintf("batch-%06d-%s", batch.Sequence, batch.ID)), nil
}

func ReadBatchDescriptor(bundleDir string) (domain.BatchDescriptor, error) {
	var descriptor domain.BatchDescriptor
	f, err := os.Open(filepath.Join(bundleDir, "batch.json"))
	if err != nil {
		return descriptor, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maxBatchJSON+1))
	if err != nil {
		return descriptor, err
	}
	if len(body) > maxBatchJSON {
		return descriptor, fmt.Errorf("batch.json exceeds %d bytes: %w", maxBatchJSON, domain.ErrInvalid)
	}
	if err = json.Unmarshal(body, &descriptor); err != nil {
		return descriptor, fmt.Errorf("decode batch.json: %w", err)
	}
	if descriptor.SchemaVersion != domain.BundleSchemaVersion || descriptor.SourceID == "" || descriptor.EpochID == "" || descriptor.BatchID == "" || descriptor.ManifestSize < 0 || descriptor.ManifestSHA256 == "" {
		return descriptor, fmt.Errorf("invalid batch descriptor: %w", domain.ErrInvalid)
	}
	return descriptor, nil
}

func (w *Workspace) DownloadBatch(ctx context.Context, batchID string, opts DownloadOptions) (BatchBundle, error) {
	var out BatchBundle
	batch, err := w.Store.GetBatch(ctx, batchID)
	if err != nil {
		return out, err
	}
	epoch, err := w.Store.GetEpoch(ctx, batch.EpochID)
	if err != nil {
		return out, err
	}
	if epoch.Status == domain.EpochCancelled {
		return out, fmt.Errorf("此下载任务已取消: %w", domain.ErrConflict)
	}
	bundleDir, err := bundleDirectory(opts.DestinationRoot, batch)
	if err != nil {
		return out, err
	}
	if err = os.MkdirAll(bundleDir, 0755); err != nil {
		return out, err
	}
	if batch.Status == domain.BatchReady {
		descriptor, readErr := ReadBatchDescriptor(bundleDir)
		if readErr != nil {
			return out, readErr
		}
		if descriptor.BatchID != batch.ID || descriptor.EpochID != batch.EpochID {
			return out, fmt.Errorf("existing bundle identity differs from client database: %w", domain.ErrConflict)
		}
		if _, err = ValidateBatchBundle(ctx, bundleDir); err != nil {
			return out, fmt.Errorf("已下载的文件不完整或已经损坏，请点击“重新下载”: %w", err)
		}
		return BatchBundle{Batch: batch, Descriptor: descriptor, Path: bundleDir}, nil
	}
	if epoch.Status == domain.EpochPlanned {
		if err = domain.ValidateEpochTransition(epoch.Status, domain.EpochDownloading); err != nil {
			return out, err
		}
		epoch.Status = domain.EpochDownloading
		if err = w.Store.UpdateEpoch(ctx, epoch); err != nil {
			return out, err
		}
	} else if epoch.Status != domain.EpochDownloading {
		return out, fmt.Errorf("同步 %s 处于 %s，不能下载: %w", epoch.ID, epoch.Status, domain.ErrConflict)
	}

	switch batch.Status {
	case domain.BatchPlanned:
		if err = domain.ValidateBatchTransition(batch.Status, domain.BatchDownloading); err != nil {
			return out, err
		}
		batch.Status = domain.BatchDownloading
		if err = w.Store.UpdateBatch(ctx, batch); err != nil {
			return out, err
		}
		fallthrough
	case domain.BatchDownloading:
		policy, err := w.Store.DownloadPolicy(ctx, epoch.ID)
		if err != nil {
			return out, err
		}
		httpClient := w.HTTP
		if !w.customHTTP {
			httpClient = common.NewHTTPClientWithTimeout(time.Duration(policy.TimeoutSeconds) * time.Second)
			defer httpClient.CloseIdleConnections()
		}
		downloader := service.Downloader{
			Plans:       w.Store,
			Exec:        w.Store,
			Progress:    w.Store,
			Fetcher:     service.HTTPFetcher{Client: httpClient},
			Concurrency: opts.Concurrency,
			Policy:      policy,
		}
		if err = downloader.DownloadBatch(ctx, batch.ID, bundleDir); err != nil {
			return out, err
		}
		batch, err = w.Store.GetBatch(ctx, batch.ID)
		if err != nil {
			return out, err
		}
		if err = domain.ValidateBatchTransition(batch.Status, domain.BatchVerifying); err != nil {
			return out, err
		}
		batch.Status = domain.BatchVerifying
		if err = w.Store.UpdateBatch(ctx, batch); err != nil {
			return out, err
		}
	case domain.BatchVerifying:
		// Download completed previously; retry only bundle finalization.
	default:
		return out, fmt.Errorf("分批 %s 处于 %s，不能下载或收尾: %w", batch.ID, batch.Status, domain.ErrConflict)
	}

	descriptor, err := (service.BundleFinalizer{
		Exec: w.Store,
		Plan: w.Store,
		OpenSQLite: func(path string) (*sql.DB, error) {
			return sql.Open("sqlite", path)
		},
	}).Finalize(ctx, batch.ID, bundleDir)
	if err != nil {
		return out, err
	}
	batch, err = w.Store.GetBatch(ctx, batch.ID)
	if err != nil {
		return out, err
	}
	batches, err := w.Store.ListBatches(ctx, batch.EpochID)
	if err != nil {
		return out, err
	}
	if allBatchesTransferReady(batches, epoch.TotalBatches) && epoch.Status == domain.EpochDownloading {
		if _, err = w.moveEpochToTransferringIfReady(ctx, epoch); err != nil {
			return out, err
		}
	}
	return BatchBundle{Batch: batch, Descriptor: descriptor, Path: bundleDir}, nil
}

// RedownloadReadyBatch clears one chosen local batch; other downloaded batches are untouched.
func (w *Workspace) RedownloadReadyBatch(ctx context.Context, batchID, destination string) error {
	batch, err := w.Store.GetBatch(ctx, batchID)
	if err != nil {
		return err
	}
	if batch.Status != domain.BatchReady {
		return fmt.Errorf("只有未导入的已下载批次可以重新下载: %w", domain.ErrConflict)
	}
	epoch, err := w.Store.GetEpoch(ctx, batch.EpochID)
	if err != nil {
		return err
	}
	if epoch.Status == domain.EpochCancelled {
		return fmt.Errorf("此下载任务已取消: %w", domain.ErrConflict)
	}
	dir, err := bundleDirectory(destination, batch)
	if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("批次目录不是普通文件夹，拒绝清理: %w", domain.ErrConflict)
		}
		for _, name := range []string{"packs", "batch.json", "manifest.sqlite", "manifest.sqlite-wal", "manifest.sqlite-shm"} {
			path := filepath.Join(dir, name)
			if err = os.RemoveAll(path); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return w.Store.ResetReadyBatch(ctx, batchID)
}
