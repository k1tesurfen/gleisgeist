// Package stations loads the station scope into the database, enriched with DB StaDa data.
package stations

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbstada"
)

// Lookup resolves an EVA number to station data. *dbstada.Client implements it.
type Lookup interface {
	StationByEVA(ctx context.Context, eva int) (*dbstada.Station, error)
}

// Row is a station as stored in the database.
type Row struct {
	Key       string
	Name      string
	EVA       *int
	StaDa     *int
	IFOPT     *string
	RIL100    *string
	Lat, Lon  *float64
	Tiers     []string
	CoveredBy *string
}

// Resolve turns the scope into rows, looking up DB stations via StaDa. A name or IFOPT id given in
// the scope file wins over StaDa.
func Resolve(ctx context.Context, scope []config.ScopeStation, lookup Lookup) ([]Row, error) {
	rows := make([]Row, 0, len(scope))
	for _, s := range scope {
		r := Row{Key: s.Key, Name: s.Name, Tiers: s.Tiers}
		if s.CoveredBy != "" {
			r.CoveredBy = ptr(s.CoveredBy)
		}
		if s.IFOPT != "" {
			r.IFOPT = ptr(s.IFOPT)
		}
		if s.EVA != 0 {
			st, err := lookup.StationByEVA(ctx, s.EVA)
			if err != nil {
				return nil, fmt.Errorf("station %s: %w", s.Key, err)
			}
			r.EVA = ptr(s.EVA)
			r.StaDa = ptr(st.Number)
			if r.Name == "" {
				r.Name = st.Name
			}
			if r.IFOPT == nil && st.IFOPT != "" {
				r.IFOPT = ptr(st.IFOPT)
			}
			if st.RIL100 != "" {
				r.RIL100 = ptr(st.RIL100)
			}
			if st.Lat != 0 || st.Lon != 0 {
				r.Lat, r.Lon = ptr(st.Lat), ptr(st.Lon)
			}
			slog.Info("station resolved", "key", s.Key, "name", r.Name, "eva", s.EVA, "ifopt", st.IFOPT)
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// Upsert writes the rows by key. Stations that left the scope keep their row (history references
// them) but lose their tiers.
func Upsert(ctx context.Context, pool *pgxpool.Pool, rows []Row) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, r.Key)
		if _, err := tx.Exec(ctx, `
			INSERT INTO station (key, name, eva, stada, ifopt, ril100, lat, lon, tiers, covered_by, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, now())
			ON CONFLICT (key) DO UPDATE SET
				name = EXCLUDED.name, eva = EXCLUDED.eva, stada = EXCLUDED.stada, ifopt = EXCLUDED.ifopt,
				ril100 = EXCLUDED.ril100, lat = EXCLUDED.lat, lon = EXCLUDED.lon, tiers = EXCLUDED.tiers,
				covered_by = EXCLUDED.covered_by, updated_at = now()`,
			r.Key, r.Name, r.EVA, r.StaDa, r.IFOPT, r.RIL100, r.Lat, r.Lon, r.Tiers, r.CoveredBy); err != nil {
			return fmt.Errorf("upsert station %s: %w", r.Key, err)
		}
		// Events of a stop that was seen before it joined the scope (e.g. the S-Bahn station on the Hbf
		// board) were stored without a station key: attach them now.
		if r.EVA != nil {
			tag, err := tx.Exec(ctx, `UPDATE stop_event SET station_key = $1 WHERE stop = $2 AND station_key IS NULL`,
				r.Key, fmt.Sprint(*r.EVA))
			if err != nil {
				return fmt.Errorf("backfill station %s: %w", r.Key, err)
			}
			if n := tag.RowsAffected(); n > 0 {
				slog.Info("station events backfilled", "key", r.Key, "events", n)
			}
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE station SET tiers = '{}', updated_at = now() WHERE NOT (key = ANY($1)) AND tiers <> '{}'`, keys); err != nil {
		return fmt.Errorf("retire stations: %w", err)
	}
	return tx.Commit(ctx)
}

func ptr[T any](v T) *T { return &v }

// Info is a station as the rest of the system uses it.
type Info struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	EVA   int      `json:"eva,omitempty"`
	IFOPT string   `json:"ifopt,omitempty"`
	Tiers []string `json:"tiers"`
	Lat   *float64 `json:"lat,omitempty"`
	Lon   *float64 `json:"lon,omitempty"`
	// CoveredBy: the station whose board delivers this one's events; not polled itself.
	CoveredBy string `json:"covered_by,omitempty"`
}

// List returns the stations that are in the scope (non-empty tiers), ordered as inserted.
func List(ctx context.Context, pool *pgxpool.Pool) ([]Info, error) {
	rows, err := pool.Query(ctx, `SELECT key, name, COALESCE(eva, 0), COALESCE(ifopt, ''), tiers, lat, lon, COALESCE(covered_by, '')
		FROM station WHERE tiers <> '{}' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Info
	for rows.Next() {
		var s Info
		if err := rows.Scan(&s.Key, &s.Name, &s.EVA, &s.IFOPT, &s.Tiers, &s.Lat, &s.Lon, &s.CoveredBy); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
