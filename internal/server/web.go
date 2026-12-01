package server

import (
	_ "embed"
	"net/http"

	"github.com/ynw0/airgap-mirror/internal/discover"
)

//go:embed web/sources.html
var sourcesHTML []byte

//go:embed web/setup.js
var setupJS []byte

func (a *API) setupScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(setupJS)
}

func (a *API) discover(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := discover.Scan(body.Path)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
