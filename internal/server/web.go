package server

import (
	"crypto/subtle"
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
	passwordOK := a.OperatorPassword != "" && subtle.ConstantTimeCompare([]byte(body.Password), []byte(a.OperatorPassword)) == 1
	if body.Username != user || !passwordOK {
		writeError(w, http.StatusUnauthorized, "账号或密码不正确")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"token": a.BearerToken})
}
