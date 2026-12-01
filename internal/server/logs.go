package server

import "net/http"

func (a *API) archiveSettings(w http.ResponseWriter, r *http.Request) {
	s, err := a.Archive.Settings(r.Context())
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, 200, s)
}
func (a *API) setArchiveSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Months int `json:"months"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Months < 1 || body.Months > 120 {
		writeError(w, 400, "归档周期须为 1 至 120 个月")
		return
	}
	if err := a.Archive.Set(r.Context(), body.Months); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (a *API) recordActivity(w http.ResponseWriter, r *http.Request) {
	var body struct{ Action, State string }
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if err := a.Archive.Record(r.Context(), body.Action, body.State); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(204)
}
