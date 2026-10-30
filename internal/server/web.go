package server

import (
	_ "embed"
	"net/http"

	"github.com/ynw0/airgap-mirror/internal/adapters/apt"
	"github.com/ynw0/airgap-mirror/internal/discover"
)

//go:embed web/index.html
var indexHTML []byte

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

func (a *API) ui(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(indexHTML)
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

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user := a.OperatorUser
	if user == "" {
		user = "admin"
	}
	passwordOK := body.Password != "" && (body.Password == a.OperatorPassword || body.Password == a.BearerToken)
	if body.Username != user || !passwordOK {
		writeError(w, http.StatusUnauthorized, "账号或密码不正确")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": a.BearerToken})
}

func (a *API) resign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path           string `json:"path"`
		SigningKeyFile string `json:"signingKeyFile"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := apt.ResignRepository(body.Path, body.SigningKeyFile)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
