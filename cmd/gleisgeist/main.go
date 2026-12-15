// Command gleisgeist runs the Gleisgeist backend: database migrations, station scope sync and, in
// later phases, the collectors, analysis and API.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/k1tesurfen/gleisgeist/internal/archive"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/fetch"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbstada"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/store"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: gleisgeist [-config file] <command>

Commands:
  migrate up        apply pending database migrations
  migrate status    show the state of all migrations
  stations sync     load config/stations.yaml into the database, enriched from DB StaDa
  version           print the version

Secrets come from the environment: GLEISGEIST_DATABASE_URL, DB_CLIENT_ID, DB_API_KEY.

Flags:
`

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(2)
		}
		slog.Error("gleisgeist failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("gleisgeist", flag.ContinueOnError)
	cfgPath := fs.String("config", envOr("GLEISGEIST_CONFIG", "config/gleisgeist.yaml"), "config file")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	cmd := fs.Args()
	if len(cmd) == 0 {
		fs.Usage()
		return flag.ErrHelp
	}
	if cmd[0] == "version" {
		fmt.Println(version)
		return nil
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	switch {
	case cmd[0] == "migrate" && len(cmd) == 2:
		if err := cfg.RequireDatabase(); err != nil {
			return err
		}
		return store.Migrate(ctx, cfg.DatabaseURL, cmd[1], os.Stdout)
	case cmd[0] == "stations" && len(cmd) == 2 && cmd[1] == "sync":
		return stationsSync(ctx, cfg)
	default:
		fs.Usage()
		return flag.ErrHelp
	}
}

func stationsSync(ctx context.Context, cfg *config.Config) error {
	if err := errors.Join(cfg.RequireDatabase(), cfg.RequireDBCredentials()); err != nil {
		return err
	}
	scope, err := config.LoadScope(cfg.StationsFile)
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	stada := &dbstada.Client{
		BaseURL:  cfg.Sources.DB.BaseURL,
		ClientID: cfg.DBClientID,
		APIKey:   cfg.DBAPIKey,
		Fetch: &fetch.Client{
			Source:      dbstada.Source,
			HTTP:        &http.Client{Timeout: cfg.HTTP.Timeout.D()},
			UserAgent:   userAgent(cfg),
			MinInterval: cfg.Sources.DB.MinInterval.D(),
			Recorder:    archive.New(pool),
		},
	}
	rows, err := stations.Resolve(ctx, scope, stada)
	if err != nil {
		return err
	}
	if err := stations.Upsert(ctx, pool, rows); err != nil {
		return err
	}
	slog.Info("stations synced", "count", len(rows))
	return nil
}

func userAgent(cfg *config.Config) string {
	return cfg.HTTP.UserAgent + " gleisgeist/" + version
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
