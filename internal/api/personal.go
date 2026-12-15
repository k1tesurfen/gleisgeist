package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

// EventTypes are the accepted personal log event types.
var EventTypes = []string{"left", "at_platform", "boarded", "transfer", "arrived", "cancelled", "delayed",
	"overcrowded", "no_info", "wrong_info", "stranded", "home_office", "note"}

type userEvent struct {
	ID         int64     `json:"id,omitempty"`
	At         time.Time `json:"at"`
	Type       string    `json:"type"`
	StationKey *string   `json:"station,omitempty"`
	JourneyID  *string   `json:"journey_id,omitempty"`
	Direction  *string   `json:"direction,omitempty"`
	Note       *string   `json:"note,omitempty"`
	Lat        *float64  `json:"lat,omitempty"`
	Lon        *float64  `json:"lon,omitempty"`
}

func (s *Server) postEvent(w http.ResponseWriter, r *http.Request) {
	var e userEvent
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if !slices.Contains(EventTypes, e.Type) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown type", "types": EventTypes})
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if e.Direction == nil && s.Profile != nil {
		// Default the direction from the travel windows, so door-to-door trips can be paired later.
		if d := s.Profile.ActiveDirection(e.At); d != "" {
			e.Direction = &d
		}
	}
	err := s.Pool.QueryRow(r.Context(), `
		INSERT INTO user_event (at, type, station_key, journey_id, direction, note, lat, lon)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		e.At, e.Type, e.StationKey, e.JourneyID, e.Direction, e.Note, e.Lat, e.Lon).Scan(&e.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

// listEvents: ?since=RFC3339|minutes&limit=100
func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	since, err := timeParam(r.URL.Query().Get("since"), time.Now().AddDate(0, 0, -7))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, err := s.Pool.Query(r.Context(), `
		SELECT id, at, type, station_key, journey_id, direction, note, lat, lon
		FROM user_event WHERE at >= $1 ORDER BY at DESC LIMIT $2`, since, intParam(r.URL.Query().Get("limit"), 100))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := []userEvent{}
	for rows.Next() {
		var e userEvent
		if err := rows.Scan(&e.ID, &e.At, &e.Type, &e.StationKey, &e.JourneyID, &e.Direction, &e.Note, &e.Lat, &e.Lon); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out, "types": EventTypes})
}
