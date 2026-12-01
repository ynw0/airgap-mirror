package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ynw0/airgap-mirror/internal/logarchive"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ynw0/airgap-mirror/internal/domain"
	"github.com/ynw0/airgap-mirror/internal/ports"
	"github.com/ynw0/airgap-mirror/internal/service"
)

type API struct {
	Archive     *logarchive.Archive
	Store       ports.ServerStore
	Catalog     ports.CatalogStore
	Registry    ports.AdapterRegistry
	Registrar   service.BundleRegistrar
	Transfer    service.TransferService
	Importer    service.ImportService
	Capsules    service.CapsuleService
	ExportJobs  *service.ExportJobs
	Capacity    ports.CapacityInspector
	BearerToken string
	Signer      *service.APTSigner
	Now         func() time.Time

	importMu      sync.Mutex
	importSources map[string]struct{}
}

// acquireImportSource coordinates file-changing import requests and cancellation
// for a source. Return a conflict instead of queuing behind a potentially long
// pack installation. Read-only status and unrelated sources remain accessible.
func (a *API) acquireImportSource(sourceID string) (func(), error) {
	a.importMu.Lock()
	defer a.importMu.Unlock()
	if _, busy := a.importSources[sourceID]; busy {
		return nil, fmt.Errorf("该软件源正在处理另一项导入请求，请在当前操作结束后重试: %w", domain.ErrConflict)
	}
	if a.importSources == nil {
		a.importSources = make(map[string]struct{})
	}
	a.importSources[sourceID] = struct{}{}
	return func() {
		a.importMu.Lock()
		delete(a.importSources, sourceID)
		a.importMu.Unlock()
	}, nil
}

func (a *API) guardImportSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := a.Store.GetImportSession(r.Context(), r.PathValue("id"))
		if err != nil {
			mapError(w, err)
			return
		}
		release, err := a.acquireImportSource(session.SourceID)
		if err != nil {
			mapError(w, err)
			return
		}
		defer release()
		next(w, r)
	}
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /mirror-list", a.publicPage)
	mux.HandleFunc("GET /mirror-list/", a.publicPage)
	mux.HandleFunc("GET /sources", a.legacySourcesRedirect)
	mux.HandleFunc("GET /api/v1/public/sources", a.publicSources)
	mux.HandleFunc("GET /api/v1/public/apt-key.asc", a.publicAptKey)
	mux.HandleFunc("GET /setup.js", a.setupScript)
	mux.HandleFunc("GET /api/v1/health", a.health)
	mux.HandleFunc("GET /", a.webUI)
	mux.HandleFunc("GET /downloads/configure-agent.sh", a.downloadAgentConfig)
	mux.HandleFunc("GET /downloads/configure-apt-signing.sh", a.downloadAPTSigningConfig)
	// npm metadata is a repository data-plane endpoint; package clients do not use the Agent bearer token.
	mux.HandleFunc("GET /npm/{sourceID}/-/ping", a.npmPing)
	mux.HandleFunc("GET /npm/{sourceID}/{package...}", a.npmPackument)
	secure := func(h http.HandlerFunc) http.Handler { return a.auth(h) }
	if a.Archive != nil {
		mux.Handle("GET /api/v1/logs/settings", secure(a.archiveSettings))
		mux.Handle("PUT /api/v1/logs/settings", secure(a.setArchiveSettings))
		mux.Handle("POST /api/v1/logs/activity", secure(a.recordActivity))
	}
	mux.Handle("GET /api/v1/capacity", secure(a.capacity))
	mux.Handle("GET /api/v1/sources", secure(a.sourcesList))
	mux.Handle("POST /api/v1/discover", secure(a.discover))
	mux.Handle("POST /api/v1/sources", secure(a.sourcesCreate))
	mux.Handle("GET /api/v1/sources/{id}", secure(a.sourceGet))
	mux.Handle("PUT /api/v1/sources/{id}", secure(a.sourceUpdate))
	mux.Handle("DELETE /api/v1/sources/{id}", secure(a.sourceDelete))
	mux.Handle("GET /api/v1/sources/{id}/state", secure(a.sourceState))
	mux.Handle("GET /api/v1/source-states", secure(a.sourceStates))
	mux.Handle("POST /api/v1/sources/{id}/catalog/reclaim", secure(a.reclaimCatalog))
	mux.Handle("GET /api/v1/epochs", secure(a.epochsList))
	mux.Handle("GET /api/v1/epochs/{id}", secure(a.epochGet))
	mux.Handle("GET /api/v1/epochs/{id}/batches", secure(a.epochBatches))
	mux.Handle("POST /api/v1/epochs/{id}/cancel", secure(a.epochCancel))
	mux.Handle("GET /api/v1/batches/{id}", secure(a.batchGet))
	mux.Handle("POST /api/v1/state/export", secure(a.stateExport))
	if a.ExportJobs != nil {
		mux.Handle("POST /api/v1/state/export-jobs", secure(a.enqueueExport))
		mux.Handle("GET /api/v1/state/export-jobs", secure(a.listExports))
		mux.Handle("GET /api/v1/state/export-jobs/{id}", secure(a.getExport))
		mux.Handle("POST /api/v1/state/export-jobs/{id}/cancel", secure(func(w http.ResponseWriter, r *http.Request) {
			if err := a.ExportJobs.Cancel(r.Context(), r.PathValue("id")); err != nil {
				mapError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
	}
	mux.Handle("GET /api/v1/state/exports/{name}", secure(a.stateDownload))
	mux.Handle("POST /api/v1/imports", secure(a.importCreate))
	mux.Handle("GET /api/v1/imports/{id}", secure(a.importGet))
	mux.Handle("HEAD /api/v1/imports/{id}/manifest", secure(a.guardImportSession(a.manifestHead)))
	mux.Handle("PATCH /api/v1/imports/{id}/manifest", secure(a.guardImportSession(a.manifestPatch)))
	mux.Handle("POST /api/v1/imports/{id}/manifest/complete", secure(a.guardImportSession(a.manifestComplete)))
	mux.Handle("HEAD /api/v1/imports/{id}/packs/{packID}", secure(a.guardImportSession(a.packHead)))
	mux.Handle("PATCH /api/v1/imports/{id}/packs/{packID}", secure(a.guardImportSession(a.packPatch)))
	mux.Handle("POST /api/v1/imports/{id}/packs/{packID}/commit", secure(a.guardImportSession(a.packCommit)))
	mux.Handle("POST /api/v1/imports/{id}/complete", secure(a.guardImportSession(a.batchComplete)))
	return mux
}
func (a *API) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.BearerToken != "" {
			h := r.Header.Get("Authorization")
			if h != "Bearer "+a.BearerToken {
				writeError(w, http.StatusUnauthorized, "未授权")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
func mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
func decodeJSON(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("解析 JSON 失败: %w", err)
	}
	return nil
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": a.now().UTC()})
}
func (a *API) capacity(w http.ResponseWriter, r *http.Request) {
	sid := r.URL.Query().Get("sourceId")
	if sid == "" {
		writeError(w, 400, "必须提供 sourceId")
		return
	}
	s, err := a.Store.GetSource(r.Context(), sid)
	if err != nil {
		mapError(w, err)
		return
	}
	c, err := a.Capacity.Inspect(r.Context(), s.RootPath)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, c)
}
func (a *API) sourcesList(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListSources(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) sourcesCreate(w http.ResponseWriter, r *http.Request) {
	var s domain.Source
	if err := decodeJSON(r, &s); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if s.ID == "" {
		id, err := domain.NewID()
		if err != nil {
			mapError(w, err)
			return
		}
		s.ID = id
	}
	if s.Name == "" || s.Type == "" || s.Provider == "" || s.RootPath == "" {
		writeError(w, 400, "必须填写 name、type、provider、rootPath")
		return
	}
	if a.Registry != nil {
		ad, err := a.Registry.Get(s.Type, s.Provider)
		if err != nil {
			mapError(w, err)
			return
		}
		if err = ad.ValidateConfig(r.Context(), s); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	now := a.now()
	s.CreatedAt = now
	s.UpdatedAt = now
	if err := a.Store.CreateSource(r.Context(), s); err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 201, s)
}
func (a *API) sourceGet(w http.ResponseWriter, r *http.Request) {
	s, err := a.Store.GetSource(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, s)
}
func (a *API) sourceUpdate(w http.ResponseWriter, r *http.Request) {
	old, err := a.Store.GetSource(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	var s domain.Source
	if err = decodeJSON(r, &s); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	s.ID = old.ID
	s.CreatedAt = old.CreatedAt
	s.UpdatedAt = a.now()
	if a.Registry != nil {
		ad, e := a.Registry.Get(s.Type, s.Provider)
		if e != nil {
			mapError(w, e)
			return
		}
		if e = ad.ValidateConfig(r.Context(), s); e != nil {
			writeError(w, 400, e.Error())
			return
		}
	}
	if err = a.Store.UpdateSource(r.Context(), s); err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, s)
}
func (a *API) sourceDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.DeleteSource(r.Context(), r.PathValue("id")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) sourceState(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.GetState(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) sourceStates(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListStates(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) epochsList(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListEpochs(r.Context(), r.URL.Query().Get("sourceId"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) epochGet(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.GetEpoch(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) epochBatches(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListBatches(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) epochCancel(w http.ResponseWriter, r *http.Request) {
	epoch, err := a.Store.GetEpoch(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	release, err := a.acquireImportSource(epoch.SourceID)
	if err != nil {
		mapError(w, err)
		return
	}
	defer release()
	v, err := a.Importer.CancelEpoch(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (a *API) batchGet(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.GetBatch(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, v)
}

type exportRequest struct {
	SourceIDs   []string `json:"sourceIds"`
	RepairJobID string   `json:"repairJobId,omitempty"`
}

func (a *API) stateExport(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	var cap domain.StateCapsule
	var path string
	var err error
	if req.RepairJobID != "" {
		if len(req.SourceIDs) != 1 {
			writeError(w, 400, "修复状态文件必须指定一个软件源")
			return
		}
		cap, path, err = a.Capsules.ExportRepair(r.Context(), req.SourceIDs[0], req.RepairJobID)
	} else {
		cap, path, err = a.Capsules.Export(r.Context(), req.SourceIDs)
	}
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"capsule": cap, "name": filepath.Base(path), "download": "/api/v1/state/exports/" + filepath.Base(path)})
}
func (a *API) stateDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if filepath.Base(name) != name || !strings.HasPrefix(name, "mirror-state-") || !strings.HasSuffix(name, ".mstate") {
		writeError(w, 400, "导出文件名无效")
		return
	}
	if a.ExportJobs != nil {
		id := strings.TrimSuffix(strings.TrimPrefix(name, "mirror-state-"), ".mstate")
		job, jobErr := a.ExportJobs.Get(r.Context(), id)
		if jobErr == nil && job.Status != "COMPLETED" {
			mapError(w, fmt.Errorf("状态文件尚未生成完成: %w", domain.ErrConflict))
			return
		}
		if jobErr != nil && !errors.Is(jobErr, domain.ErrNotFound) {
			mapError(w, jobErr)
			return
		}
	}
	path := filepath.Join(a.Capsules.OutputDir, name)
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		writeError(w, 404, "导出文件不存在")
		return
	}
	if err != nil {
		mapError(w, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		mapError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	// Published export files are immutable. A strong validator prevents a
	// resumed download from appending bytes from a different export.
	w.Header().Set("ETag", fmt.Sprintf("\"%s-%d-%d\"", name, st.Size(), st.ModTime().UnixNano()))
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

type createImportRequest struct {
	RequestID  string                 `json:"requestId"`
	Descriptor domain.BatchDescriptor `json:"descriptor"`
}

func (a *API) importCreate(w http.ResponseWriter, r *http.Request) {
	var req createImportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	release, err := a.acquireImportSource(req.Descriptor.SourceID)
	if err != nil {
		mapError(w, err)
		return
	}
	defer release()
	v, err := a.Registrar.Register(r.Context(), req.RequestID, req.Descriptor)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 201, v)
}
func (a *API) importGet(w http.ResponseWriter, r *http.Request) {
	s, err := a.Store.GetImportSession(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	packs, err := a.Store.ListImportPacks(r.Context(), s.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"session": s, "packs": packs})
}
func (a *API) manifestHead(w http.ResponseWriter, r *http.Request) {
	s, err := a.Store.GetImportSession(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	off, err := a.Transfer.ManifestOffset(r.Context(), s.ID)
	if err != nil {
		mapError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(off, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(s.ManifestSize, 10))
	w.WriteHeader(204)
}
func parsePatch(r *http.Request) (int64, int64, error) {
	off, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil {
		return 0, 0, domain.ErrInvalid
	}
	if r.ContentLength < 0 {
		return 0, 0, fmt.Errorf("Content-Length is required: %w", domain.ErrInvalid)
	}
	if r.ContentLength > service.MaxUploadChunk {
		return 0, 0, fmt.Errorf("chunk exceeds %d bytes: %w", service.MaxUploadChunk, domain.ErrInvalid)
	}
	return off, r.ContentLength, nil
}
func (a *API) manifestPatch(w http.ResponseWriter, r *http.Request) {
	off, n, err := parsePatch(r)
	if err != nil {
		mapError(w, err)
		return
	}
	next, err := a.Transfer.AppendManifest(r.Context(), r.PathValue("id"), off, r.Body, n)
	if err != nil {
		w.Header().Set("Upload-Offset", strconv.FormatInt(next, 10))
		mapError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(next, 10))
	w.WriteHeader(204)
}
func (a *API) manifestComplete(w http.ResponseWriter, r *http.Request) {
	if err := a.Transfer.CompleteManifest(r.Context(), r.PathValue("id")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *API) packHead(w http.ResponseWriter, r *http.Request) {
	p, err := a.Store.GetImportPack(r.Context(), r.PathValue("id"), r.PathValue("packID"))
	if err != nil {
		mapError(w, err)
		return
	}
	off, err := a.Transfer.PackOffset(r.Context(), p.SessionID, p.PackID)
	if err != nil {
		mapError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(off, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(p.ExpectedSize, 10))
	w.WriteHeader(204)
}
func (a *API) packPatch(w http.ResponseWriter, r *http.Request) {
	off, n, err := parsePatch(r)
	if err != nil {
		mapError(w, err)
		return
	}
	next, err := a.Transfer.AppendPack(r.Context(), r.PathValue("id"), r.PathValue("packID"), off, r.Body, n)
	if err != nil {
		w.Header().Set("Upload-Offset", strconv.FormatInt(next, 10))
		mapError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(next, 10))
	w.WriteHeader(204)
}
func (a *API) packCommit(w http.ResponseWriter, r *http.Request) {
	if err := a.Importer.CommitPack(r.Context(), r.PathValue("id"), r.PathValue("packID")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *API) batchComplete(w http.ResponseWriter, r *http.Request) {
	if err := a.Importer.CompleteBatch(r.Context(), r.PathValue("id")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(204)
}

func Shutdown(ctx context.Context, s *http.Server) error { return s.Shutdown(ctx) }

func (a *API) reclaimCatalog(w http.ResponseWriter, r *http.Request) {
	store, ok := a.Store.(interface {
		ReclaimCatalogHistory(context.Context, string) (domain.CatalogReclaimResult, error)
	})
	if !ok {
		mapError(w, domain.ErrInvalid)
		return
	}
	out, err := store.ReclaimCatalogHistory(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) enqueueExport(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	job, err := a.ExportJobs.Enqueue(r.Context(), req.SourceIDs, req.RepairJobID)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}
func (a *API) listExports(w http.ResponseWriter, r *http.Request) {
	jobs, err := a.ExportJobs.Store.ListExportJobs(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}
func (a *API) getExport(w http.ResponseWriter, r *http.Request) {
	j, err := a.ExportJobs.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, j)
}
