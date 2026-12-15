package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/k1tesurfen/gleisgeist/internal/collector"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
	"github.com/k1tesurfen/gleisgeist/internal/ingest"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/store"
)

// runAll runs migrations, then the collector, analysis and API until ctx is cancelled.
func runAll(ctx context.Context, cfg *config.Config) error {
	if err := errors.Join(cfg.RequireDatabase(), cfg.RequireDBCredentials()); err != nil {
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

	// Sync the station scope when the database has none yet or the scope file lists a station the
	// database doesn't know.
	scope, err := config.LoadScope(cfg.StationsFile)
	if err != nil {
		return err
	}
	have, err := stations.List(ctx, pool)
	if err != nil {
		return err
	}
	if !covers(have, scope) {
		if err := syncStations(ctx, cfg, pool); err != nil {
			return err
		}
		if have, err = stations.List(ctx, pool); err != nil {
			return err
		}
	}

	profile, err := config.LoadProfile(cfg.ProfileFile)
	if err != nil {
		return err
	}

	writer, err := ingest.New(ctx, pool)
	if err != nil {
		return err
	}
	bus := events.NewBus()
	col := &collector.Collector{
		Config: cfg, Stations: have, Boards: boardsClient(cfg, pool), VVS: vvsClient(cfg, pool),
		Writer: writer, Bus: bus,
	}

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return col.Run(ctx) })
	for _, svc := range services(cfg, profile, pool, bus, col, have) {
		g.Go(func() error { return svc(ctx) })
	}
	slog.Info("gleisgeist running", "version", version, "stations", len(have))
	return g.Wait()
}

func covers(have []stations.Info, scope []config.ScopeStation) bool {
	keys := make([]string, len(have))
	for i, h := range have {
		keys[i] = h.Key
	}
	for _, s := range scope {
		if !slices.Contains(keys, s.Key) {
			return false
		}
	}
	return len(have) == len(scope)
}
