package analyze

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
)

// Station keys the analysis relies on (config/stations.yaml).
const (
	HbfKey   = "stuttgart-hbf"
	TramHub  = "hauptbahnhof-klett"
	leadTime = 45 * time.Minute // a travel window counts as active this long before it starts
)

// Situation is the computed state of the commute.
type Situation struct {
	At        time.Time `json:"at"`
	Version   int64     `json:"version"`   // unix milliseconds of the last material change
	Level     string    `json:"level"`     // worst relevant level
	Direction string    `json:"direction"` // to_work, to_home, or "" outside the travel windows
	Alert     bool      `json:"alert"`     // inside a travel window and not ok
	Headline  string    `json:"headline"`

	Hbf         Stress           `json:"hbf"`
	ToWork      Corridor         `json:"corridor_to_work"`
	ToHome      Corridor         `json:"corridor_to_home"`
	Tram        Tram             `json:"stadtbahn"`
	Disruptions []DisruptionInfo `json:"disruptions"`
}

// DisruptionInfo is a disruption message relevant to the commute.
type DisruptionInfo struct {
	ID       string    `json:"id"`
	Source   string    `json:"source"`
	Cause    string    `json:"cause,omitempty"`
	Title    string    `json:"title,omitempty"`
	Text     string    `json:"text,omitempty"`
	Lines    []string  `json:"lines,omitempty"`
	LastSeen time.Time `json:"last_seen"`
}

// Analyzer keeps the current situation up to date.
type Analyzer struct {
	Pool    *pgxpool.Pool
	Config  *config.Config
	Profile *config.Profile
	Bus     *events.Bus

	mu  sync.RWMutex
	cur *Situation
	// changed is closed and replaced when the situation changes.
	changed chan struct{}
}

// Current returns the latest situation (nil before the first computation).
func (a *Analyzer) Current() *Situation {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cur
}

// Changed returns a channel that is closed at the next situation update.
func (a *Analyzer) Changed() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.changed == nil {
		a.changed = make(chan struct{})
	}
	return a.changed
}

// Run recomputes on new data (at most every 10 s) and at least every 30 s, and stores a snapshot per
// minute. Blocks until ctx is done.
func (a *Analyzer) Run(ctx context.Context) error {
	sig, cancel := a.Bus.Subscribe()
	defer cancel()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	var lastStored time.Time
	for {
		start := time.Now()
		s, err := a.Compute(ctx, &Snapshot{Pool: a.Pool})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("analysis failed", "err", err)
		} else {
			a.publish(s)
			if minute := start.Truncate(time.Minute); minute.After(lastStored) {
				if err := a.store(ctx, s, minute); err != nil {
					slog.Warn("storing status snapshot failed", "err", err)
				} else {
					lastStored = minute
				}
			}
		}
		// Throttle, then wait for new data or the ticker.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10*time.Second - time.Since(start)):
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sig:
		case <-tick.C:
		}
	}
}

func (a *Analyzer) publish(s *Situation) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil && a.cur.Level == s.Level && a.cur.Headline == s.Headline && a.cur.Alert == s.Alert &&
		a.cur.Direction == s.Direction {
		s.Version = a.cur.Version
	} else {
		s.Version = s.At.UnixMilli()
	}
	a.cur = s
	if a.changed != nil {
		close(a.changed)
	}
	a.changed = make(chan struct{})
}

// Compute builds the situation from a snapshot (live or replay).
func (a *Analyzer) Compute(ctx context.Context, snap *Snapshot) (*Situation, error) {
	now := snap.Now().In(a.Config.Location)
	home, work := a.Profile.Home, a.Profile.Work
	s := &Situation{At: now}

	hbf, err := snap.AtStation(ctx, HbfKey, "D", now.Add(-30*time.Minute), now.Add(30*time.Minute))
	if err != nil {
		return nil, err
	}
	s.Hbf = ComputeStress(hbf)

	toWork, err := snap.Legs(ctx, home, HbfKey, now.Add(-30*time.Minute), now.Add(90*time.Minute))
	if err != nil {
		return nil, err
	}
	s.ToWork = ComputeCorridor(toWork)
	toHome, err := snap.Legs(ctx, HbfKey, home, now.Add(-30*time.Minute), now.Add(90*time.Minute))
	if err != nil {
		return nil, err
	}
	s.ToHome = ComputeCorridor(toHome)

	// Direction: the active travel window, counting the lead time before it.
	s.Direction = a.Profile.ActiveDirection(now)
	if s.Direction == "" {
		s.Direction = a.Profile.ActiveDirection(now.Add(leadTime))
	}

	// The Stadtbahn lines that matter: on the way home those serving the stop you leave from (it may
	// differ from the morning stop), otherwise those serving the work stop.
	tramStop := work
	if s.Direction == config.ToHome {
		tramStop = a.Profile.LeaveStop()
	}
	lines, err := a.tramLines(ctx, tramStop)
	if err != nil {
		return nil, err
	}
	var trams []Event
	for _, st := range []string{TramHub, tramStop} {
		ev, err := snap.AtStation(ctx, st, "D", now.Add(-10*time.Minute), now.Add(30*time.Minute))
		if err != nil {
			return nil, err
		}
		trams = append(trams, ev...)
	}
	s.Tram = ComputeTram(trams, lines)
	s.Tram.Stop = tramStop

	var corridor Corridor
	switch s.Direction {
	case config.ToWork:
		corridor = s.ToWork
		s.Level = Worse(Worse(s.ToWork.Level, s.Tram.Level), s.Hbf.Level)
	case config.ToHome:
		corridor = s.ToHome
		s.Level = Worse(Worse(s.ToHome.Level, s.Tram.Level), s.Hbf.Level)
	default:
		s.Level = Worse(Worse(Worse(s.ToWork.Level, s.ToHome.Level), s.Tram.Level), s.Hbf.Level)
		corridor = s.ToWork
		if levelRank[s.ToHome.Level] > levelRank[s.ToWork.Level] {
			corridor = s.ToHome
		}
	}
	s.Alert = s.Direction != "" && levelRank[s.Level] >= levelRank[LevelDegraded]
	s.Headline = a.headline(s, corridor)

	s.Disruptions, err = a.disruptions(ctx, now, append(toWork, toHome...), lines)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (a *Analyzer) headline(s *Situation, c Corridor) string {
	var parts []string
	if h := Headline(c, 3, a.Config.Location); h != "" {
		parts = append(parts, h)
	}
	if levelRank[s.Hbf.Level] >= levelRank[LevelDegraded] {
		parts = append(parts, "Hbf stress "+ftoa(s.Hbf.Index)+" ("+itoa(s.Hbf.Delayed)+" late, "+itoa(s.Hbf.Cancelled)+" cancelled)")
	}
	if levelRank[s.Tram.Level] >= levelRank[LevelDegraded] {
		parts = append(parts, "Stadtbahn "+itoa(s.Tram.Delayed)+" late, "+itoa(s.Tram.Cancelled)+" cancelled")
	}
	if len(parts) == 0 {
		if s.Level == LevelOK {
			return "all quiet"
		}
		return "no data"
	}
	return strings.Join(parts, "; ")
}

// tramLines returns the regular Stadtbahn lines of a last-mile stop: lines with at least
// minLineShare of its departures during the last two weeks and a number in their name. Diversions,
// depot runs and odd names (a bare "U") stay out of the status; the router still uses those trips.
// minLineShare is the share of a stop's departures a line needs to count as one of its lines.
const minLineShare = 0.03

func (a *Analyzer) tramLines(ctx context.Context, stop string) ([]string, error) {
	rows, err := a.Pool.Query(ctx, `
		SELECT line FROM (
			SELECT j.line, count(*) AS n, sum(count(*)) OVER () AS total
			FROM stop_event e JOIN journey j ON j.id = e.journey_id
			WHERE e.station_key = $1 AND e.kind = 'D' AND j.type = 'STADTBAHN'
			  AND e.sched > now() - interval '14 days' AND j.line ~ '[0-9]'
			GROUP BY j.line) l
		WHERE n >= $2 * total
		ORDER BY 1`, stop, minLineShare)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		lines = append(lines, l)
	}
	return lines, rows.Err()
}

// disruptions returns DB disruptions attached to the corridor legs and VVS disruptions for the tram
// lines that are valid now.
func (a *Analyzer) disruptions(ctx context.Context, now time.Time, legs []Leg, tramLines []string) ([]DisruptionInfo, error) {
	var journeys []string
	for _, l := range legs {
		journeys = append(journeys, l.Dep.JourneyID)
	}
	rows, err := a.Pool.Query(ctx, `
		SELECT d.id, d.source, COALESCE(d.cause, ''), COALESCE(d.title, ''), COALESCE(d.text, ''), d.lines, d.last_seen
		FROM disruption d
		WHERE (d.source = 'db' AND d.id IN (
		          SELECT unnest(e.disruptions) FROM stop_event e WHERE e.journey_id = ANY($1)))
		   OR (d.source = 'vvs' AND d.lines && $2
		       AND COALESCE(d.valid_from, '-infinity') <= $3 AND COALESCE(d.valid_to, 'infinity') >= $3
		       AND d.last_seen > $3 - interval '1 hour')
		ORDER BY d.last_seen DESC
		LIMIT 50`, journeys, tramLines, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DisruptionInfo
	for rows.Next() {
		var d DisruptionInfo
		if err := rows.Scan(&d.ID, &d.Source, &d.Cause, &d.Title, &d.Text, &d.Lines, &d.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (a *Analyzer) store(ctx context.Context, s *Situation, at time.Time) error {
	type row struct {
		scope, level string
		score        *float64
		details      any
	}
	idx := s.Hbf.Index
	rows := []row{
		{"hbf", s.Hbf.Level, &idx, map[string]any{"departures": s.Hbf.Total, "delayed": s.Hbf.Delayed, "cancelled": s.Hbf.Cancelled, "by_type": s.Hbf.ByType}},
		{"corridor-to-work", s.ToWork.Level, nil, corridorDetails(s.ToWork, a.Config.Location)},
		{"corridor-to-home", s.ToHome.Level, nil, corridorDetails(s.ToHome, a.Config.Location)},
		{"stadtbahn", s.Tram.Level, nil, map[string]any{"departures": s.Tram.Total, "delayed": s.Tram.Delayed, "cancelled": s.Tram.Cancelled, "median_delay_min": s.Tram.MedianMin}},
	}
	for _, r := range rows {
		details, _ := json.Marshal(r.details)
		if _, err := a.Pool.Exec(ctx, `INSERT INTO status_snapshot (at, scope, level, score, details) VALUES ($1, $2, $3, $4, $5)`,
			at, r.scope, r.level, r.score, details); err != nil {
			return err
		}
	}
	return nil
}

func corridorDetails(c Corridor, loc *time.Location) map[string]any {
	return map[string]any{"trains": c.Trains, "delayed": c.Delayed, "cancelled": c.Cancelled,
		"median_delay_min": c.MedianMin, "max_delay_min": c.MaxMin, "headline": Headline(c, 5, loc)}
}
