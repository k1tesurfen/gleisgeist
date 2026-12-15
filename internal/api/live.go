package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/analyze"
)

// live streams plans as server-sent events. Same query parameters as /advice. While a client is
// connected, the network stations are polled in hot mode.
//
// Events: "plan" (the plan), "pulse" (the pulse), and ": ping" comments as keep-alives.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	req, err := s.directionRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	ctx := r.Context()
	stations := s.Planner.NetworkStations()
	s.Collector.Boost(stations)
	slog.Info("live session started", "from", req.From, "to", req.To)
	defer slog.Info("live session ended", "from", req.From, "to", req.To)

	send := func(event string, v any) bool {
		data, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	update := func() bool {
		req.At = time.Now()
		p, err := s.Planner.Plan(ctx, &analyze.Snapshot{Pool: s.Pool}, req)
		if err != nil {
			return send("error", map[string]string{"error": err.Error()})
		}
		return send("plan", p) && send("pulse", pulseOf(s.currentOrEmpty()))
	}
	if !update() {
		return
	}

	sig, cancel := s.Bus.Subscribe()
	defer cancel()
	refresh := time.NewTicker(15 * time.Second) // verdicts depend on the clock
	defer refresh.Stop()
	reboost := time.NewTicker(s.Config.Collector.Boost.Duration.D() / 2)
	defer reboost.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reboost.C:
			s.Collector.Boost(stations)
		case <-refresh.C:
			if !update() {
				return
			}
			last = time.Now()
		case <-sig:
			if wait := 2*time.Second - time.Since(last); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
			if !update() {
				return
			}
			last = time.Now()
		}
	}
}
