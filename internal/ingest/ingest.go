// Package ingest writes normalized batches into the database. A stop event's history row
// (stop_event_obs) is only written when something observable changed, so polling the same unchanged
// board every minute costs almost nothing.
package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/model"
)

// Writer persists batches.
type Writer struct {
	pool *pgxpool.Pool
	// mu serializes writes: overlapping boards (e.g. an S-Bahn on several station boards) would
	// otherwise lock the same stop_event rows in different orders.
	mu sync.Mutex
	// stations maps stop ids (EVA numbers and IFOPT ids) to station keys.
	stations map[string]string
}

// New loads the station map and returns a writer.
func New(ctx context.Context, pool *pgxpool.Pool) (*Writer, error) {
	w := &Writer{pool: pool}
	if err := w.ReloadStations(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

// ReloadStations refreshes the stop id to station key map.
func (w *Writer) ReloadStations(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, `SELECT key, eva, ifopt FROM station`)
	if err != nil {
		return err
	}
	m := map[string]string{}
	for rows.Next() {
		var key string
		var eva *int
		var ifopt *string
		if err := rows.Scan(&key, &eva, &ifopt); err != nil {
			return err
		}
		if eva != nil {
			m[fmt.Sprint(*eva)] = key
		}
		if ifopt != nil {
			m[*ifopt] = key
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	w.mu.Lock()
	w.stations = m
	w.mu.Unlock()
	return nil
}

// StationKey returns the station key for a stop id, or "".
func (w *Writer) StationKey(stop string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stations[stop]
}

// Stats reports what a Write changed.
type Stats struct {
	Events  int // stop events in the batch
	New     int // first time seen
	Changed int // observable change, history row written
}

type current struct {
	rt          time.Time
	timeType    string
	platformRT  *string
	cancelled   bool
	causeCodes  []int32
	disruptions []string
}

// Write persists one batch in a single transaction.
func (w *Writer) Write(ctx context.Context, b *model.Batch) (Stats, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var st Stats
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if err := w.writeJourneys(ctx, tx, b); err != nil {
			return err
		}
		if err := writeCauses(ctx, tx, b); err != nil {
			return err
		}
		if err := writeDisruptions(ctx, tx, b); err != nil {
			return err
		}
		var err error
		st, err = w.writeEvents(ctx, tx, b)
		return err
	})
	return st, err
}

func (w *Writer) writeJourneys(ctx context.Context, tx pgx.Tx, b *model.Batch) error {
	batch := &pgx.Batch{}
	for _, j := range b.Journeys {
		tw := j.TravelsWith
		if tw == nil {
			tw = []string{}
		}
		batch.Queue(`
			INSERT INTO journey (id, source, service_date, type, category, line, number, operator, origin,
			                     destination, travels_with, first_seen, last_seen)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
			ON CONFLICT (id) DO UPDATE SET
				type = EXCLUDED.type, category = EXCLUDED.category, line = EXCLUDED.line,
				number = EXCLUDED.number, operator = COALESCE(NULLIF(EXCLUDED.operator, ''), journey.operator),
				origin = EXCLUDED.origin, destination = EXCLUDED.destination,
				travels_with = (SELECT ARRAY(SELECT DISTINCT unnest(journey.travels_with || EXCLUDED.travels_with))),
				last_seen = GREATEST(journey.last_seen, EXCLUDED.last_seen)`,
			j.ID, j.Source, j.ServiceDate, j.Type, j.Category, j.Line, j.Number, j.Operator, j.Origin,
			j.Destination, tw, b.SeenAt)
	}
	return tx.SendBatch(ctx, batch).Close()
}

func writeCauses(ctx context.Context, tx pgx.Tx, b *model.Batch) error {
	batch := &pgx.Batch{}
	for _, c := range b.Causes {
		batch.Queue(`
			INSERT INTO cause_code (code, text, first_seen, last_seen) VALUES ($1, $2, $3, $3)
			ON CONFLICT (code) DO UPDATE SET text = EXCLUDED.text,
				last_seen = GREATEST(cause_code.last_seen, EXCLUDED.last_seen)`,
			c.Code, c.Text, b.SeenAt)
	}
	return tx.SendBatch(ctx, batch).Close()
}

func writeDisruptions(ctx context.Context, tx pgx.Tx, b *model.Batch) error {
	batch := &pgx.Batch{}
	for _, d := range b.Disruptions {
		lines := d.Lines
		if lines == nil {
			lines = []string{}
		}
		batch.Queue(`
			INSERT INTO disruption (id, source, cause, effect, priority, title, text, lines, provider,
			                        valid_from, valid_to, first_seen, last_seen)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
			ON CONFLICT (id) DO UPDATE SET
				cause = EXCLUDED.cause, effect = EXCLUDED.effect, priority = EXCLUDED.priority,
				title = EXCLUDED.title, text = EXCLUDED.text,
				lines = CASE WHEN cardinality(EXCLUDED.lines) > 0 THEN EXCLUDED.lines ELSE disruption.lines END,
				provider = COALESCE(NULLIF(EXCLUDED.provider, ''), disruption.provider),
				valid_from = COALESCE(EXCLUDED.valid_from, disruption.valid_from),
				valid_to = COALESCE(EXCLUDED.valid_to, disruption.valid_to),
				last_seen = GREATEST(disruption.last_seen, EXCLUDED.last_seen)`,
			d.ID, d.Source, d.Cause, d.Effect, d.Priority, d.Title, d.Text, lines, d.Provider,
			d.ValidFrom, d.ValidTo, b.SeenAt)
	}
	return tx.SendBatch(ctx, batch).Close()
}

func (w *Writer) writeEvents(ctx context.Context, tx pgx.Tx, b *model.Batch) (Stats, error) {
	// Deduplicate by key, last one wins.
	byKey := map[model.Key]*model.StopEvent{}
	var order []model.Key
	for i := range b.Events {
		k := b.Events[i].Key()
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = &b.Events[i]
	}
	st := Stats{Events: len(order)}
	if len(order) == 0 {
		return st, nil
	}

	// Load the current state of these events.
	jids := make([]string, len(order))
	stops := make([]string, len(order))
	kinds := make([]string, len(order))
	for i, k := range order {
		jids[i], stops[i], kinds[i] = k.JourneyID, k.Stop, string(k.Kind)
	}
	rows, err := tx.Query(ctx, `
		SELECT e.journey_id, e.stop, e.kind, e.rt, e.time_type, e.platform_rt, e.cancelled, e.cause_codes, e.disruptions
		FROM stop_event e
		JOIN unnest($1::text[], $2::text[], $3::text[]) AS k(j, s, kd)
		  ON e.journey_id = k.j AND e.stop = k.s AND e.kind = k.kd
		FOR UPDATE OF e`, jids, stops, kinds)
	if err != nil {
		return st, fmt.Errorf("load stop events: %w", err)
	}
	have := map[model.Key]current{}
	for rows.Next() {
		var k model.Key
		var kind string
		var c current
		if err := rows.Scan(&k.JourneyID, &k.Stop, &kind, &c.rt, &c.timeType, &c.platformRT, &c.cancelled, &c.causeCodes, &c.disruptions); err != nil {
			return st, err
		}
		k.Kind = kind[0]
		have[k] = c
	}
	if err := rows.Err(); err != nil {
		return st, err
	}

	batch := &pgx.Batch{}
	for _, k := range order {
		e := byKey[k]
		c, exists := have[k]
		changed := !exists || !same(c, e)
		var extra []byte
		if e.Extra != nil {
			extra, _ = json.Marshal(e.Extra)
		}
		station := w.stations[e.Stop]
		var stationKey *string
		if station != "" {
			stationKey = &station
		}
		batch.Queue(`
			INSERT INTO stop_event (journey_id, stop, kind, station_key, sched, rt, time_type, platform_sched,
			                        platform_rt, cancelled, cause_codes, disruptions, extra, first_seen, last_seen, changed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11, $12, $13, $14, $14, $14)
			ON CONFLICT (journey_id, stop, kind) DO UPDATE SET
				station_key = EXCLUDED.station_key, sched = EXCLUDED.sched, rt = EXCLUDED.rt,
				time_type = EXCLUDED.time_type,
				platform_sched = COALESCE(EXCLUDED.platform_sched, stop_event.platform_sched),
				platform_rt = EXCLUDED.platform_rt, cancelled = EXCLUDED.cancelled,
				cause_codes = EXCLUDED.cause_codes, disruptions = EXCLUDED.disruptions,
				extra = EXCLUDED.extra,
				last_seen = GREATEST(stop_event.last_seen, EXCLUDED.last_seen),
				changed_at = CASE WHEN $15 THEN EXCLUDED.changed_at ELSE stop_event.changed_at END`,
			e.JourneyID, e.Stop, string(e.Kind), stationKey, e.Sched, e.RT, e.TimeType, e.PlatformSched,
			e.PlatformRT, e.Cancelled, e.CauseCodes, e.Disruptions, extra, b.SeenAt, changed)
		if changed {
			if exists {
				st.Changed++
			} else {
				st.New++
			}
			batch.Queue(`
				INSERT INTO stop_event_obs (seen_at, journey_id, stop, kind, rt, time_type, platform_rt, cancelled,
				                            cause_codes, disruptions)
				VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10)`,
				b.SeenAt, e.JourneyID, e.Stop, string(e.Kind), e.RT, e.TimeType, e.PlatformRT, e.Cancelled,
				e.CauseCodes, e.Disruptions)
		}
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return st, fmt.Errorf("write stop events: %w", err)
	}
	return st, nil
}

func same(c current, e *model.StopEvent) bool {
	p := ""
	if c.platformRT != nil {
		p = *c.platformRT
	}
	return c.rt.Equal(e.RT) && c.timeType == e.TimeType && p == e.PlatformRT && c.cancelled == e.Cancelled &&
		slices.Equal(c.causeCodes, e.CauseCodes) && slices.Equal(c.disruptions, e.Disruptions)
}
