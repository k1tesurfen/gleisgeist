package api

import (
	"net/http"
	"strconv"
	"time"
)

// Statistics over completed stop events (time type REAL) and cancellations. Learning tier 1.

func (s *Server) statsParams(r *http.Request) (station, kind, typ string, days int) {
	q := r.URL.Query()
	station = q.Get("station")
	if station == "" {
		station = s.Profile.Home
	}
	kind = q.Get("kind")
	if kind != "A" {
		kind = "D"
	}
	typ = q.Get("type")
	if typ == "" {
		typ = "REGIONAL_TRAIN"
	}
	return station, kind, typ, intParam(q.Get("days"), 30)
}

// statsReliability: per line and hour of day at a station. ?station&kind&type&days
func (s *Server) statsReliability(w http.ResponseWriter, r *http.Request) {
	station, kind, typ, days := s.statsParams(r)
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT line, extract(hour FROM sched AT TIME ZONE $5)::int AS hour,
		       count(*) AS events,
		       count(*) FILTER (WHERE cancelled) AS cancelled,
		       round(avg(delay_s) FILTER (WHERE NOT cancelled) / 60.0, 1) AS avg_delay_min,
		       round((percentile_cont(0.5) WITHIN GROUP (ORDER BY delay_s) FILTER (WHERE NOT cancelled) / 60.0)::numeric, 1) AS p50_min,
		       round((percentile_cont(0.9) WITHIN GROUP (ORDER BY delay_s) FILTER (WHERE NOT cancelled) / 60.0)::numeric, 1) AS p90_min,
		       round(avg((delay_s >= 300)::int) FILTER (WHERE NOT cancelled), 3) AS late_share
		FROM stop_event_delay
		WHERE station_key = $1 AND kind = $2 AND type = $3 AND sched > now() - make_interval(days => $4)
		  AND sched < now() AND (time_type = 'REAL' OR cancelled)
		GROUP BY 1, 2 ORDER BY 1, 2`, station, kind, typ, days, s.Config.Timezone)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"station": station, "kind": kind, "type": typ, "days": days, "rows": rows})
}

// statsWeekdays: per weekday (ISO, 1 = Monday) at a station. ?station&kind&type&days
func (s *Server) statsWeekdays(w http.ResponseWriter, r *http.Request) {
	station, kind, typ, days := s.statsParams(r)
	if r.URL.Query().Get("days") == "" {
		days = 90
	}
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT extract(isodow FROM sched AT TIME ZONE $5)::int AS weekday,
		       count(*) AS events,
		       count(*) FILTER (WHERE cancelled) AS cancelled,
		       round(avg(delay_s) FILTER (WHERE NOT cancelled) / 60.0, 1) AS avg_delay_min,
		       round((percentile_cont(0.9) WITHIN GROUP (ORDER BY delay_s) FILTER (WHERE NOT cancelled) / 60.0)::numeric, 1) AS p90_min,
		       round(avg((delay_s >= 300)::int) FILTER (WHERE NOT cancelled), 3) AS late_share,
		       count(DISTINCT service_date) AS days
		FROM stop_event_delay
		WHERE station_key = $1 AND kind = $2 AND type = $3 AND sched > now() - make_interval(days => $4)
		  AND sched < now() AND (time_type = 'REAL' OR cancelled)
		GROUP BY 1 ORDER BY 1`, station, kind, typ, days, s.Config.Timezone)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"station": station, "kind": kind, "type": typ, "days": days, "rows": rows})
}

// statsCauses: cause codes with how often they appear and the final delay that followed. ?days
// The first step of the dice analysis (A6).
func (s *Server) statsCauses(w http.ResponseWriter, r *http.Request) {
	days := intParam(r.URL.Query().Get("days"), 30)
	rows, err := queryMaps(r.Context(), s.Pool, `
		WITH tagged AS (
			SELECT e.journey_id, e.delay_s, e.cancelled, e.operator, unnest(e.cause_codes) AS code
			FROM stop_event_delay e
			WHERE e.sched > now() - make_interval(days => $1) AND e.sched < now()
			  AND (e.time_type = 'REAL' OR e.cancelled))
		SELECT t.code, c.text, count(*) AS events, count(DISTINCT t.journey_id) AS journeys,
		       count(*) FILTER (WHERE t.cancelled) AS cancelled,
		       round(avg(t.delay_s) FILTER (WHERE NOT t.cancelled) / 60.0, 1) AS avg_final_delay_min,
		       round((percentile_cont(0.9) WITHIN GROUP (ORDER BY t.delay_s) FILTER (WHERE NOT t.cancelled) / 60.0)::numeric, 1) AS p90_min,
		       array_agg(DISTINCT t.operator) AS operators
		FROM tagged t LEFT JOIN cause_code c ON c.code = t.code
		GROUP BY t.code, c.text ORDER BY events DESC`, days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "rows": rows})
}

// statsStatus: the stored status snapshots. ?scope=hbf&hours=24 (or from/to)
func (s *Server) statsStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "hbf"
	}
	hours := intParam(q.Get("hours"), 24)
	from, err := timeParam(q.Get("from"), time.Now().Add(-time.Duration(hours)*time.Hour))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to, err := timeParam(q.Get("to"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT at, level, score, details FROM status_snapshot
		WHERE scope = $1 AND at >= $2 AND at <= $3 ORDER BY at`, scope, from, to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scope": scope, "from": from, "to": to, "count": strconv.Itoa(len(rows)), "rows": rows})
}
