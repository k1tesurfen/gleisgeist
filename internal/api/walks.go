package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/k1tesurfen/gleisgeist/internal/walks"
)

// listWalks: every walk with its estimate, measurements summary and effective times, plus the
// measurements themselves (newest first).
func (s *Server) listWalks(w http.ResponseWriter, r *http.Request) {
	ms, err := s.Walks.Measurements(r.Context(), r.URL.Query().Get("walk"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.Walks.Current(r.Context()).Items(), "measurements": ms, "median_of_last": walks.Lastn,
	})
}

// postWalkMeasurement: {"pace": "normal"|"run", "seconds": 95, "note": "..."} for walk {id}.
func (s *Server) postWalkMeasurement(w http.ResponseWriter, r *http.Request) {
	var m walks.Measurement
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	m.ID, m.Walk = 0, r.PathValue("id")
	m, err := s.Walks.Add(r.Context(), m)
	switch {
	case errors.Is(err, walks.ErrUnknownWalk):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, walks.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusCreated, m)
	}
}

func (s *Server) deleteWalkMeasurement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id must be a number")
		return
	}
	ok, err := s.Walks.Delete(r.Context(), id)
	switch {
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	case !ok:
		writeError(w, http.StatusNotFound, "no such measurement")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
