package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/collector"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
)

// services returns the long-running services besides the collector.
func services(cfg *config.Config, profile *config.Profile, pool *pgxpool.Pool, bus *events.Bus,
	col *collector.Collector, st []stations.Info) []func(context.Context) error {
	return nil
}

func reprocessCmd(ctx context.Context, cfg *config.Config, args []string) error {
	return errors.New("reprocess: not implemented yet")
}

func replayCmd(ctx context.Context, cfg *config.Config, args []string) error {
	return errors.New("replay: not implemented yet")
}
