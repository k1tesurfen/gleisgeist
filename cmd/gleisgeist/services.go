package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/analyze"
	"github.com/k1tesurfen/gleisgeist/internal/api"
	"github.com/k1tesurfen/gleisgeist/internal/archive"
	"github.com/k1tesurfen/gleisgeist/internal/collector"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
	"github.com/k1tesurfen/gleisgeist/internal/ingest"
	"github.com/k1tesurfen/gleisgeist/internal/model"
	"github.com/k1tesurfen/gleisgeist/internal/plan"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbboards"
	"github.com/k1tesurfen/gleisgeist/internal/source/vvsefa"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/store"
	"github.com/k1tesurfen/gleisgeist/internal/walks"
)

// services returns the long-running services besides the collector: analysis and API.
func services(cfg *config.Config, profile *config.Profile, pool *pgxpool.Pool, bus *events.Bus,
	col *collector.Collector, st []stations.Info) []func(context.Context) error {
	an := &analyze.Analyzer{Pool: pool, Config: cfg, Profile: profile, Bus: bus}
	ws := &walks.Store{Net: cfg.Network, Doors: walks.DoorsFromProfile(profile), Pool: pool}
	planner := &plan.Planner{Config: cfg, Profile: profile, Stations: st, Walks: ws}
	srv := &api.Server{Pool: pool, Config: cfg, Profile: profile, Analyzer: an, Collector: col, Planner: planner,
		Walks: ws, Bus: bus, Stations: st, Version: version}
	return []func(context.Context) error{an.Run, srv.Serve}
}

// parse turns an archived response back into a batch, by source and endpoint.
func parse(source, endpoint string, body []byte, seenAt time.Time, loc *time.Location) (*model.Batch, error) {
	switch {
	case source == dbboards.Source:
		return dbboards.Parse(body, endpoint, seenAt)
	case source == vvsefa.Source && endpoint == vvsefa.EndpointDepartures:
		return vvsefa.ParseDepartures(body, seenAt, loc)
	case source == vvsefa.Source && endpoint == vvsefa.EndpointDisruptions:
		return vvsefa.ParseDisruptions(body, seenAt)
	}
	return nil, nil // not a normalized source (e.g. StaDa)
}

// reprocessCmd rebuilds all normalized tables from the raw archive: the payoff of "raw first". Run it
// after a parser fix. It deletes the normalized data first, so it needs --yes.
func reprocessCmd(ctx context.Context, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("reprocess", flag.ContinueOnError)
	yes := fs.Bool("yes", false, "really delete and rebuild the normalized tables")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*yes {
		return errors.New("reprocess deletes journey, stop_event, stop_event_obs, cause_code and disruption and rebuilds them from raw_fetch; stop the running service first and pass --yes")
	}
	if err := cfg.RequireDatabase(); err != nil {
		return err
	}
	if err := store.Migrate(ctx, cfg.DatabaseURL, "up", os.Stdout); err != nil {
		return err
	}
	pool, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `TRUNCATE stop_event_obs, stop_event, journey, cause_code, disruption`); err != nil {
		return err
	}
	writer, err := ingest.New(ctx, pool)
	if err != nil {
		return err
	}
	arc := archive.New(pool)

	// Walk the archive in time order, one day at a time to keep memory bounded.
	var first, last time.Time
	if err := pool.QueryRow(ctx, `SELECT min(fetched_at), max(fetched_at) FROM raw_fetch`).Scan(&first, &last); err != nil {
		return err
	}
	var total, failed int
	var st ingest.Stats
	for day := first.Truncate(24 * time.Hour); !day.After(last); day = day.Add(24 * time.Hour) {
		type item struct {
			at               time.Time
			source, endpoint string
			hash             []byte
		}
		rows, err := pool.Query(ctx, `
			SELECT fetched_at, source, endpoint, body_hash FROM raw_fetch
			WHERE fetched_at >= $1 AND fetched_at < $2 AND http_status = 200 AND body_hash IS NOT NULL
			  AND source <> 'db-stada'
			ORDER BY fetched_at`, day, day.Add(24*time.Hour))
		if err != nil {
			return err
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.at, &it.source, &it.endpoint, &it.hash); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		rows.Close()
		for _, it := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			body, err := arc.Body(ctx, it.hash)
			if err != nil {
				return err
			}
			b, err := parse(it.source, it.endpoint, body, it.at, cfg.Location)
			if err != nil {
				failed++
				slog.Warn("reprocess: parse failed", "at", it.at, "source", it.source, "err", err)
				continue
			}
			if b == nil {
				continue
			}
			s, err := writer.Write(ctx, b)
			if err != nil {
				return err
			}
			st.Events += s.Events
			st.New += s.New
			st.Changed += s.Changed
			total++
		}
		slog.Info("reprocess: day done", "day", day.Format("2006-01-02"), "responses", len(items))
	}
	slog.Info("reprocess finished", "responses", total, "parse_failures", failed, "events", st.Events,
		"stop_events", st.New, "changes", st.Changed)
	return nil
}

// replayCmd prints the computed situation for a past period from the archived history.
func replayCmd(ctx context.Context, cfg *config.Config, args []string) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	fromS := fs.String("from", "", "start (RFC3339 or YYYY-MM-DDTHH:MM, local time)")
	toS := fs.String("to", "", "end (default: from + 4h)")
	step := fs.Duration("step", 5*time.Minute, "step")
	if err := fs.Parse(args); err != nil {
		return err
	}
	from, err := parseLocal(*fromS, cfg.Location)
	if err != nil {
		return fmt.Errorf("-from: %w", err)
	}
	to := from.Add(4 * time.Hour)
	if *toS != "" {
		if to, err = parseLocal(*toS, cfg.Location); err != nil {
			return fmt.Errorf("-to: %w", err)
		}
	}
	pool, err := openDB(ctx, cfg, false)
	if err != nil {
		return err
	}
	defer pool.Close()
	profile, err := config.LoadProfile(cfg.ProfileFile)
	if err != nil {
		return err
	}
	an := &analyze.Analyzer{Pool: pool, Config: cfg, Profile: profile}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TIME\tLEVEL\tHBF\tTO WORK\tTO HOME\tSTADTBAHN\tHEADLINE")
	for t := from; !t.After(to); t = t.Add(*step) {
		s, err := an.Compute(ctx, &analyze.Snapshot{Pool: pool, AsOf: t})
		if err != nil {
			return err
		}
		fmt.Fprintf(tw, "%s\t%s\t%.1f %s\t%s\t%s\t%s\t%s\n", t.In(cfg.Location).Format("2006-01-02 15:04"), s.Level,
			s.Hbf.Index, s.Hbf.Level, s.ToWork.Level, s.ToHome.Level, s.Tram.Level, s.Headline)
	}
	return tw.Flush()
}

func parseLocal(s string, loc *time.Location) (time.Time, error) {
	if s == "" {
		return time.Time{}, errors.New("required")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02T15:04", s, loc)
}
