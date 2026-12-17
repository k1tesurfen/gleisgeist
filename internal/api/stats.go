package api

import (
	"net/http"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/analyze"
	"github.com/k1tesurfen/gleisgeist/internal/config"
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

// statsCommute: the delay you get on your own commute, per weekday. ?direction=to_work|to_home
// &days=90&hours=window|all
//
// Trains: every train from the origin to the destination of the direction (home station and
// Stuttgart Hbf), not only the ones at one station. Hours: by default only departures inside the travel
// window of the direction, on weekdays; hours=all takes every hour and day.
//
// Each train counts with the delay you would arrive with: its actual arrival minus its planned
// arrival, never below zero (arriving early is not a gain you can use). A cancelled train counts with
// the arrival of the next train that ran, minus the cancelled train's planned arrival. Trains whose
// arrival is not confirmed yet (no actual time) are left out.
func (s *Server) statsCommute(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dir := q.Get("direction")
	if dir == "" {
		dir = config.ToWork
	}
	from, to := s.Profile.Home, analyze.HbfKey
	switch dir {
	case config.ToWork:
	case config.ToHome:
		from, to = to, from
	default:
		writeError(w, http.StatusBadRequest, "direction must be to_work or to_home")
		return
	}
	days := intParam(q.Get("days"), 90)
	hours := q.Get("hours")
	if hours != "all" {
		hours = "window"
	}
	winFrom, winTo := 0, 24*60
	win := s.Profile.Windows[dir]
	if hours == "window" {
		f, err1 := clockMinutes(win.From)
		t, err2 := clockMinutes(win.To)
		if err1 != nil || err2 != nil {
			writeError(w, http.StatusInternalServerError, "travel window of "+dir+" not configured")
			return
		}
		winFrom, winTo = f, t
	}
	rows, err := queryMaps(r.Context(), s.Pool, `
		WITH trips AS (
			SELECT d.journey_id, d.service_date, d.sched AS dep_sched, a.sched AS arr_sched, a.rt AS arr_rt,
			       (d.cancelled OR a.cancelled) AS cancelled
			FROM stop_event_delay d
			JOIN stop_event a ON a.journey_id = d.journey_id AND a.station_key = $2 AND a.kind = 'A'
			                 AND a.sched > d.sched
			WHERE d.station_key = $1 AND d.kind = 'D' AND d.type <> 'BUS'
			  AND d.sched > now() - make_interval(days => $3 + 1) AND a.sched < now() - interval '5 minutes'
			  AND (a.time_type = 'REAL' OR d.cancelled OR a.cancelled)
		), picked AS (
			SELECT t.*, extract(isodow FROM t.dep_sched AT TIME ZONE $4)::int AS weekday,
			       CASE WHEN NOT t.cancelled THEN greatest(0, extract(epoch FROM t.arr_rt - t.arr_sched))
			            ELSE (SELECT greatest(0, extract(epoch FROM min(n.arr_rt) - t.arr_sched))
			                  FROM trips n WHERE NOT n.cancelled AND n.dep_sched >= t.dep_sched)
			       END AS late_s
			FROM trips t
			WHERE t.dep_sched > now() - make_interval(days => $3)
			  AND ($7 OR (extract(isodow FROM t.dep_sched AT TIME ZONE $4) <= 5
			       AND extract(hour FROM t.dep_sched AT TIME ZONE $4) * 60 + extract(minute FROM t.dep_sched AT TIME ZONE $4)
			           BETWEEN $5 AND $6 - 1))
		)
		SELECT weekday, count(*) AS trains, count(*) FILTER (WHERE cancelled) AS cancelled,
		       round(avg(late_s) / 60.0, 1) AS avg_delay_min,
		       round((percentile_cont(0.5) WITHIN GROUP (ORDER BY late_s) / 60.0)::numeric, 1) AS p50_min,
		       round((percentile_cont(0.9) WITHIN GROUP (ORDER BY late_s) / 60.0)::numeric, 1) AS p90_min,
		       round(avg((late_s >= 300)::int), 3) AS late_share,
		       count(DISTINCT service_date) AS days
		FROM picked GROUP BY 1 ORDER BY 1`, from, to, days, s.Config.Timezone, winFrom, winTo, hours == "all")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := map[string]any{"direction": dir, "from": from, "to": to, "days": days, "hours": hours, "rows": rows}
	if hours == "window" {
		out["window"] = map[string]string{"from": win.From, "to": win.To}
	}
	writeJSON(w, http.StatusOK, out)
}

func clockMinutes(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, err
	}
	return t.Hour()*60 + t.Minute(), nil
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
	writeJSON(w, http.StatusOK, map[string]any{"scope": scope, "from": from, "to": to, "count": len(rows), "rows": rows})
}

// statsForecast: forecast accuracy by horizon and transport type (A2). ?days
func (s *Server) statsForecast(w http.ResponseWriter, r *http.Request) {
	days := intParam(r.URL.Query().Get("days"), 30)
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT horizon_min, type, operator, count(*) AS events,
		       round(avg(abs(error_s)) / 60.0, 1) AS mean_abs_error_min,
		       round(avg(error_s) / 60.0, 1) AS bias_min,
		       round(avg((abs(error_s) <= 120)::int), 3) AS within_2min,
		       round(avg((error_s < -120)::int), 3) AS too_optimistic
		FROM forecast_at_horizon
		WHERE sched > now() - make_interval(days => $1)
		GROUP BY 1, 2, 3 HAVING count(*) >= 5 ORDER BY 2, 3, 1`, days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "rows": rows,
		"note": "error = forecast - actual; negative bias means forecasts were too optimistic"})
}

// statsSegments: where delay is built up and recovered (A1). ?days&line
func (s *Server) statsSegments(w http.ResponseWriter, r *http.Request) {
	days := intParam(r.URL.Query().Get("days"), 30)
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT line, from_station, to_station, count(*) AS runs,
		       round(avg(gained_s) / 60.0, 1) AS avg_gained_min,
		       round((percentile_cont(0.9) WITHIN GROUP (ORDER BY gained_s) / 60.0)::numeric, 1) AS p90_gained_min,
		       round(avg(dep_delay_s) / 60.0, 1) AS avg_dep_delay_min
		FROM segment_delay
		WHERE dep_sched > now() - make_interval(days => $1) AND ($2 = '' OR line = $2)
		GROUP BY 1, 2, 3 HAVING count(*) >= 3 ORDER BY avg_gained_min DESC`, days, r.URL.Query().Get("line"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "rows": rows})
}

// statsDice: do journeys keep their stated reason? (A6, first cut) ?days
func (s *Server) statsDice(w http.ResponseWriter, r *http.Request) {
	days := intParam(r.URL.Query().Get("days"), 30)
	rows, err := queryMaps(r.Context(), s.Pool, `
		SELECT operator, count(*) AS journeys_with_reason,
		       count(*) FILTER (WHERE distinct_codes > 1) AS changed_reason,
		       round(avg((distinct_codes > 1)::int), 3) AS share_changed,
		       round(avg(distinct_codes), 2) AS avg_distinct_codes,
		       max(distinct_codes) AS max_distinct_codes
		FROM journey_causes
		WHERE service_date > (now() - make_interval(days => $1))::date
		GROUP BY 1 ORDER BY 2 DESC`, days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "rows": rows})
}

// statsLedger: personal door-to-door trips and time lost against the median (needs gg log events).
func (s *Server) statsLedger(w http.ResponseWriter, r *http.Request) {
	days := intParam(r.URL.Query().Get("days"), 90)
	rows, err := queryMaps(r.Context(), s.Pool, `
		WITH t AS (SELECT * FROM personal_trip WHERE day > (now() - make_interval(days => $1))::date),
		     m AS (SELECT direction, percentile_cont(0.5) WITHIN GROUP (ORDER BY minutes) AS median FROM t GROUP BY 1)
		SELECT t.day, t.direction, t.started, t.arrived, t.minutes, round(m.median) AS median_minutes,
		       greatest(t.minutes - round(m.median), 0)::integer AS lost_minutes
		FROM t JOIN m USING (direction) ORDER BY t.day DESC, t.direction`, days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lost := 0
	for _, row := range rows {
		if v, ok := row["lost_minutes"].(int32); ok {
			lost += int(v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days, "trips": len(rows), "lost_minutes": lost, "rows": rows})
}
