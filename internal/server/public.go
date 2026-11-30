package server

import (
	"encoding/json"
	"net/http"

	"github.com/ynw0/airgap-mirror/internal/domain"
)

// publicSourceView 是不登录也能看到的源。不含磁盘路径、上游地址和私钥路径。
type publicSourceView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	PublicURL  string   `json:"publicUrl"`
	Enabled    bool     `json:"enabled"`
	Suite      string   `json:"suite,omitempty"`
	Components []string `json:"components,omitempty"`
	Channels   []string `json:"channels,omitempty"`
	Entry      string   `json:"entry,omitempty"`
}

func (a *API) legacySourcesRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/mirror-list", http.StatusFound)
}

func (a *API) publicPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(sourcesHTML)
}

func (a *API) publicSources(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.ListSources(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	out := make([]publicSourceView, 0, len(rows))
	for _, src := range rows {
		out = append(out, projectPublicSource(src))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) publicAptKey(w http.ResponseWriter, r *http.Request) {
	if a.Signer == nil {
		writeError(w, http.StatusNotFound, "还没有可用的 APT 公钥")
		return
	}
	body, err := a.Signer.ExportPublicKey(r.Context())
	if err != nil {
		writeError(w, http.StatusNotFound, "还没有可用的 APT 公钥")
		return
	}
	w.Header().Set("Content-Type", "application/pgp-keys; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func projectPublicSource(src domain.Source) publicSourceView {
	view := publicSourceView{
		ID:        src.ID,
		Name:      src.Name,
		Type:      string(src.Type),
		PublicURL: src.PublicURL,
		Enabled:   src.Enabled,
	}
	if len(src.ConfigJSON) == 0 {
		return view
	}
	var cfg struct {
		Suite      string   `json:"suite"`
		Components []string `json:"components"`
		Channels   []string `json:"channels"`
		Entry      string   `json:"entry"`
	}
	if err := json.Unmarshal(src.ConfigJSON, &cfg); err != nil {
		return view
	}
	if src.Type == domain.SourceAPT {
		view.Suite = cfg.Suite
		view.Components = cfg.Components
	}
	if src.Type == domain.SourceConda {
		view.Channels = cfg.Channels
	}
	if src.Type == domain.SourceJenkins {
		view.Entry = cfg.Entry
	}
	return view
}
