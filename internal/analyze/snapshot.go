// Package analyze computes the situation: the Hbf stress index, corridor status per direction and the
// Stadtbahn status. All computations read stop events through one snapshot query, which can be the live
// state or the state as of a past moment (replay from stop_event_obs).
package analyze

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Event is a stop event with its journey attributes, as seen at the snapshot time.
type Event struct {
	JourneyID  string    `json:"journey_id"`
	Stop       string    `json:"stop"`
	Kind       string    `json:"kind"`
	StationKey string    `json:"station"`
	Sched      time.Time `json:"sched"`
	RT         time.Time `json:"rt"`
	TimeType   string    `json:"time_type"`
	Platform   string    `json:"platform,omitempty"`
	Cancelled  bool      `json:"cancelled"`
	CauseCodes []int32   `json:"cause_codes,omitempty"`
	Type       string    `json:"type"`
	Line       string    `json:"line"`
	Number     string    `json:"number"`
	Operator   string    `json:"operator,omitempty"`
	Origin     string    `json:"origin,omitempty"`
	Dest       string    `json:"destination,omitempty"`
}

// Delay returns the delay, and false without real-time data.
func (e *Event) Delay() (time.Duration, bool) {
	if e.TimeType == "SCHEDULE" {
		return 0, false
	}
	return e.RT.Sub(e.Sched), true
}

// DelayMin is the delay in whole minutes (0 without real-time data).
func (e *Event) DelayMin() int {
	d, _ := e.Delay()
	return int(d.Round(time.Minute) / time.Minute)
}

// Snapshot reads stop events either live or as of a past time.
type Snapshot struct {
	Pool *pgxpool.Pool
	// AsOf is the snapshot time. Zero means live (current state of stop_event).
	AsOf time.Time
}

// Now is the reference time of the snapshot.
func (s *Snapshot) Now() time.Time {
	if s.AsOf.IsZero() {
		return time.Now()
	}
	return s.AsOf
}

// events CTE: the state of every stop event, live or as of $1. $1 is always bound (ignored when live).
func (s *Snapshot) cte() string {
	if s.AsOf.IsZero() {
		return `WITH ev AS (
			SELECT journey_id, stop, kind, station_key, sched, rt, time_type, platform_rt, cancelled, cause_codes
			FROM stop_event WHERE $1::timestamptz IS NOT NULL)`
	}
	return `WITH ev AS (
		SELECT DISTINCT ON (o.journey_id, o.stop, o.kind)
			o.journey_id, o.stop, o.kind, e.station_key, e.sched, o.rt, o.time_type, o.platform_rt, o.cancelled,
			o.cause_codes
		FROM stop_event_obs o
		JOIN stop_event e ON e.journey_id = o.journey_id AND e.stop = o.stop AND e.kind = o.kind
		WHERE o.seen_at <= $1 AND o.seen_at > $1 - interval '12 hours'
		ORDER BY o.journey_id, o.stop, o.kind, o.seen_at DESC)`
}

const eventCols = `ev.journey_id, ev.stop, ev.kind, COALESCE(ev.station_key, ''), ev.sched, ev.rt, ev.time_type,
	COALESCE(ev.platform_rt, ''), ev.cancelled, ev.cause_codes, COALESCE(j.type, ''), COALESCE(j.line, ''),
	COALESCE(j.number, ''), COALESCE(j.operator, ''), COALESCE(j.origin, ''), COALESCE(j.destination, '')`

// AtStation returns the stop events of kind ('A' or 'D') at a station with planned time in [from, to).
func (s *Snapshot) AtStation(ctx context.Context, station, kind string, from, to time.Time) ([]Event, error) {
	q := s.cte() + `
		SELECT ` + eventCols + `
		FROM ev JOIN journey j ON j.id = ev.journey_id
		WHERE ev.station_key = $2 AND ev.kind = $3 AND ev.sched >= $4 AND ev.sched < $5
		ORDER BY ev.sched, j.line`
	return s.query(ctx, q, s.Now(), station, kind, from, to)
}

// Leg is a journey's departure at one station and its later arrival at another.
type Leg struct {
	Dep Event `json:"dep"`
	Arr Event `json:"arr"`
}

// Cancelled reports whether the leg is cancelled at either end.
func (l *Leg) Cancelled() bool { return l.Dep.Cancelled || l.Arr.Cancelled }

// WorstDelay is the larger of departure and arrival delay in minutes.
func (l *Leg) WorstDelay() int { return max(l.Dep.DelayMin(), l.Arr.DelayMin()) }

// Legs returns journeys departing from one station (planned departure in [from, to)) that later arrive
// at another station.
func (s *Snapshot) Legs(ctx context.Context, fromStation, toStation string, from, to time.Time) ([]Leg, error) {
	q := s.cte() + `,
		dep AS (SELECT ev.* FROM ev WHERE ev.station_key = $2 AND ev.kind = 'D' AND ev.sched >= $4 AND ev.sched < $5),
		arr AS (SELECT ev.* FROM ev WHERE ev.station_key = $3 AND ev.kind = 'A')
		SELECT ` + eventCols + `,
			arr.journey_id, arr.stop, arr.kind, COALESCE(arr.station_key, ''), arr.sched, arr.rt, arr.time_type,
			COALESCE(arr.platform_rt, ''), arr.cancelled, arr.cause_codes
		FROM dep ev
		JOIN arr ON arr.journey_id = ev.journey_id AND arr.sched > ev.sched
		JOIN journey j ON j.id = ev.journey_id
		ORDER BY ev.sched`
	rows, err := s.Pool.Query(ctx, q, s.Now(), fromStation, toStation, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Leg
	for rows.Next() {
		var l Leg
		d := &l.Dep
		a := &l.Arr
		if err := rows.Scan(&d.JourneyID, &d.Stop, &d.Kind, &d.StationKey, &d.Sched, &d.RT, &d.TimeType, &d.Platform,
			&d.Cancelled, &d.CauseCodes, &d.Type, &d.Line, &d.Number, &d.Operator, &d.Origin, &d.Dest,
			&a.JourneyID, &a.Stop, &a.Kind, &a.StationKey, &a.Sched, &a.RT, &a.TimeType, &a.Platform, &a.Cancelled,
			&a.CauseCodes); err != nil {
			return nil, err
		}
		a.Type, a.Line, a.Number, a.Operator, a.Origin, a.Dest = d.Type, d.Line, d.Number, d.Operator, d.Origin, d.Dest
		out = append(out, l)
	}
	return out, rows.Err()
}

// Window returns all stop events at the given stations with planned time in [from, to). Used by the
// router.
func (s *Snapshot) Window(ctx context.Context, stations []string, from, to time.Time) ([]Event, error) {
	q := s.cte() + `
		SELECT ` + eventCols + `
		FROM ev JOIN journey j ON j.id = ev.journey_id
		WHERE ev.station_key = ANY($2) AND ev.sched >= $3 AND ev.sched < $4
		ORDER BY ev.journey_id, ev.sched, ev.kind`
	return s.query(ctx, q, s.Now(), stations, from, to)
}

func (s *Snapshot) query(ctx context.Context, q string, args ...any) ([]Event, error) {
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.JourneyID, &e.Stop, &e.Kind, &e.StationKey, &e.Sched, &e.RT, &e.TimeType, &e.Platform,
			&e.Cancelled, &e.CauseCodes, &e.Type, &e.Line, &e.Number, &e.Operator, &e.Origin, &e.Dest); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
