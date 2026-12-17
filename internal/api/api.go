// Package api serves the Gleisgeist HTTP API (see api/openapi.yaml). It is meant to be reachable only
// inside the tailnet; there is no authentication.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/k1tesurfen/gleisgeist/internal/webui"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/analyze"
	"github.com/k1tesurfen/gleisgeist/internal/collector"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
	"github.com/k1tesurfen/gleisgeist/internal/plan"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/walks"
)

// Server holds the dependencies of the handlers.
type Server struct {
	Pool      *pgxpool.Pool
	Config    *config.Config
	Profile   *config.Profile
	Analyzer  *analyze.Analyzer
	Collector *collector.Collector
	Planner   *plan.Planner
	Walks     *walks.Store
	Bus       *events.Bus
	Stations  []stations.Info
	Version   string
}

// Handler returns the HTTP handler with all routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1", s.index)
	mux.HandleFunc("GET /api/v1/pulse", s.pulse)
	mux.HandleFunc("GET /api/v1/situation", s.situation)
	mux.HandleFunc("GET /api/v1/stations", s.stations)
	mux.HandleFunc("GET /api/v1/departures", s.departures)
	mux.HandleFunc("GET /api/v1/journeys/{id}", s.journey)
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/route", s.route)
	mux.HandleFunc("GET /api/v1/advice", s.advice)
	mux.HandleFunc("GET /api/v1/live", s.live)
	mux.HandleFunc("POST /api/v1/events", s.postEvent)
	mux.HandleFunc("GET /api/v1/events", s.listEvents)
	mux.HandleFunc("GET /api/v1/stats/reliability", s.statsReliability)
	mux.HandleFunc("GET /api/v1/stats/weekdays", s.statsWeekdays)
	mux.HandleFunc("GET /api/v1/stats/commute", s.statsCommute)
	mux.HandleFunc("GET /api/v1/walks", s.listWalks)
	mux.HandleFunc("POST /api/v1/walks/{id}/measurements", s.postWalkMeasurement)
	mux.HandleFunc("DELETE /api/v1/walk-measurements/{id}", s.deleteWalkMeasurement)
	mux.HandleFunc("GET /api/v1/stats/causes", s.statsCauses)
	mux.HandleFunc("GET /api/v1/stats/status", s.statsStatus)
	mux.HandleFunc("GET /api/v1/stats/forecast", s.statsForecast)
	mux.HandleFunc("GET /api/v1/stats/segments", s.statsSegments)
	mux.HandleFunc("GET /api/v1/stats/dice", s.statsDice)
	mux.HandleFunc("GET /api/v1/stats/ledger", s.statsLedger)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})
	mux.Handle("/", webui.Handler())
	return logRequests(mux)
}

// Serve runs the HTTP server until ctx is done. A failure to listen (e.g. port taken) is logged and
// retried instead of returned: the collector in the same process must keep running.
func (s *Server) Serve(ctx context.Context) error {
	for {
		err := s.serveOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		slog.Error("api server failed, retrying in 30s", "addr", s.Config.Server.Listen, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Second):
		}
	}
}

func (s *Server) serveOnce(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.Config.Server.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	slog.Info("api listening", "addr", ln.Addr().String())
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		return ctx.Err()
	case err := <-errc:
		return err
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name": "gleisgeist", "version": s.Version,
		"endpoints": []string{"/api/v1/pulse", "/api/v1/situation", "/api/v1/stations", "/api/v1/departures",
			"/api/v1/journeys/{id}", "/api/v1/health", "/api/v1/route", "/api/v1/advice", "/api/v1/live",
			"/api/v1/events", "/api/v1/stats/reliability", "/api/v1/stats/weekdays", "/api/v1/stats/commute", "/api/v1/stats/causes",
			"/api/v1/stats/status", "/api/v1/stats/forecast", "/api/v1/stats/segments", "/api/v1/stats/dice",
			"/api/v1/stats/ledger", "/api/v1/walks", "/api/v1/walks/{id}/measurements",
			"/api/v1/walk-measurements/{id}"},
	})
}

// Pulse is the small, cheap status for polling every minute.
type Pulse struct {
	Level     string    `json:"level"`
	Version   int64     `json:"version"`
	Alert     bool      `json:"alert"`
	Direction string    `json:"direction"`
	Headline  string    `json:"headline"`
	HbfStress float64   `json:"hbf_stress"`
	UpdatedAt time.Time `json:"updated_at"`
}

func pulseOf(sit *analyze.Situation) Pulse {
	return Pulse{Level: sit.Level, Version: sit.Version, Alert: sit.Alert, Direction: sit.Direction,
		Headline: sit.Headline, HbfStress: sit.Hbf.Index, UpdatedAt: sit.At}
}

func (s *Server) pulse(w http.ResponseWriter, r *http.Request) {
	sit := s.Analyzer.Current()
	if sit == nil {
		writeError(w, http.StatusServiceUnavailable, "no situation computed yet")
		return
	}
	etag := `"` + strconv.FormatInt(sit.Version, 10) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, pulseOf(sit))
}

func (s *Server) situation(w http.ResponseWriter, r *http.Request) {
	sit := s.Analyzer.Current()
	if sit == nil {
		writeError(w, http.StatusServiceUnavailable, "no situation computed yet")
		return
	}
	writeJSON(w, http.StatusOK, sit)
}

func (s *Server) stations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"stations": s.Stations, "network": s.Planner.NetworkStations(),
		"home": s.Profile.Home, "work": s.Profile.Work, "work_leave": s.Profile.LeaveStop()})
}

// departures: ?station=key&kind=D|A&from=RFC3339&minutes=60&type=STADTBAHN
func (s *Server) departures(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	station := q.Get("station")
	if station == "" {
		writeError(w, http.StatusBadRequest, "station is required")
		return
	}
	kind := strings.ToUpper(q.Get("kind"))
	if kind == "" {
		kind = "D"
	}
	from, err := timeParam(q.Get("from"), time.Now().Add(-10*time.Minute))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	minutes := min(max(intParam(q.Get("minutes"), 60), 1), 360)
	snap := &analyze.Snapshot{Pool: s.Pool}
	evs, err := snap.AtStation(r.Context(), station, kind, from, from.Add(time.Duration(minutes)*time.Minute))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if t := q.Get("type"); t != "" {
		filtered := evs[:0]
		for _, e := range evs {
			if strings.EqualFold(e.Type, t) {
				filtered = append(filtered, e)
			}
		}
		evs = filtered
	}
	if evs == nil {
		evs = []analyze.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"station": station, "kind": kind, "from": from, "events": evs})
}

func (s *Server) journey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()
	var j struct {
		ID          string    `json:"id"`
		Source      string    `json:"source"`
		ServiceDate time.Time `json:"service_date"`
		Type        string    `json:"type"`
		Line        string    `json:"line"`
		Number      string    `json:"number"`
		Operator    string    `json:"operator"`
		Origin      string    `json:"origin"`
		Destination string    `json:"destination"`
		TravelsWith []string  `json:"travels_with"`
	}
	err := s.Pool.QueryRow(ctx, `SELECT id, source, service_date, COALESCE(type,''), COALESCE(line,''),
		COALESCE(number,''), COALESCE(operator,''), COALESCE(origin,''), COALESCE(destination,''), travels_with
		FROM journey WHERE id = $1`, id).Scan(&j.ID, &j.Source, &j.ServiceDate, &j.Type, &j.Line, &j.Number,
		&j.Operator, &j.Origin, &j.Destination, &j.TravelsWith)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "journey not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stops, err := queryMaps(ctx, s.Pool, `
		SELECT stop, kind, station_key, sched, rt, time_type, delay_s, platform_sched, platform_rt, cancelled,
		       cause_codes, disruptions, first_seen, last_seen, changed_at
		FROM stop_event_delay WHERE journey_id = $1 ORDER BY sched, kind`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	history, err := queryMaps(ctx, s.Pool, `
		SELECT seen_at, stop, kind, rt, time_type, platform_rt, cancelled, cause_codes
		FROM stop_event_obs WHERE journey_id = $1 ORDER BY seen_at, stop, kind`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"journey": j, "stops": stops, "history": history})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	sources, err := queryMaps(r.Context(), s.Pool, `
		SELECT source, endpoint, count(*) AS requests_1h,
		       count(*) FILTER (WHERE http_status IS DISTINCT FROM 200) AS failed_1h,
		       max(fetched_at) AS last_request,
		       max(fetched_at) FILTER (WHERE http_status = 200) AS last_success,
		       round(avg(duration_ms)) AS avg_ms
		FROM raw_fetch WHERE fetched_at > now() - interval '1 hour'
		GROUP BY source, endpoint ORDER BY source, endpoint`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobs := s.Collector.Health()
	failing := 0
	for _, j := range jobs {
		if j.Failures > 0 {
			failing++
		}
	}
	status := "ok"
	if failing > 0 {
		status = "degraded"
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "version": s.Version, "failing_jobs": failing,
		"sources": sources, "jobs": jobs})
}

// route: ?from=key&to=key&at=RFC3339&walk=minutes&max=4&bus=1
func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at, err := timeParam(q.Get("at"), time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req := plan.Request{From: q.Get("from"), To: q.Get("to"), At: at, Walk: walkParam(q.Get("walk")),
		Max: intParam(q.Get("max"), 4), AllowBus: q.Get("bus") == "1"}
	p, err := s.Planner.Plan(r.Context(), &analyze.Snapshot{Pool: s.Pool}, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// advice: ?direction=to_work|to_home (default: the active travel window, else to_home)
func (s *Server) advice(w http.ResponseWriter, r *http.Request) {
	req, err := s.directionRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := s.Planner.Plan(r.Context(), &analyze.Snapshot{Pool: s.Pool}, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": p, "situation": pulseOf(s.currentOrEmpty())})
}

func (s *Server) directionRequest(r *http.Request) (plan.Request, error) {
	q := r.URL.Query()
	dir := q.Get("direction")
	if dir == "" {
		dir = s.Profile.ActiveDirection(time.Now().In(s.Config.Location))
		if dir == "" {
			dir = config.ToHome
		}
	}
	from, to, err := s.Planner.Endpoints(dir)
	if err != nil {
		return plan.Request{}, err
	}
	if f := q.Get("from"); f != "" {
		from = f
	}
	if t := q.Get("to"); t != "" {
		to = t
	}
	at, err := timeParam(q.Get("at"), time.Now())
	if err != nil {
		return plan.Request{}, err
	}
	return plan.Request{From: from, To: to, At: at, Walk: walkParam(q.Get("walk")), Max: intParam(q.Get("max"), 4),
		AllowBus: q.Get("bus") == "1"}, nil
}

func (s *Server) currentOrEmpty() *analyze.Situation {
	if sit := s.Analyzer.Current(); sit != nil {
		return sit
	}
	return &analyze.Situation{Level: analyze.LevelUnknown}
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// timeParam accepts RFC3339, a relative offset in minutes ("+30", "-15") or empty (default).
func timeParam(v string, def time.Time) (time.Time, error) {
	if v == "" {
		return def, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Now().Add(time.Duration(n) * time.Minute), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q: use RFC3339 or an offset in minutes", v)
}

func intParam(v string, def int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}

// walkParam: minutes to the platform; empty means "use the profile" (-1).
func walkParam(v string) time.Duration {
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n) * time.Minute
	}
	return -1
}

// queryMaps runs a query and returns rows as maps (for flexible read-only endpoints).
func queryMaps(ctx context.Context, pool *pgxpool.Pool, q string, args ...any) ([]map[string]any, error) {
	rows, err := pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	fields := rows.FieldDescriptions()
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		m := make(map[string]any, len(vals))
		for i, f := range fields {
			m[f.Name] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush passes through so server-sent events work behind the logger.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status >= 400 || r.URL.Path != "/api/v1/pulse" {
			slog.Debug("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
		}
	})
}
