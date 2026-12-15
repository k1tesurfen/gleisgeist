// Command gleisgeist runs the Gleisgeist backend: collectors, analysis, API and maintenance commands.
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
	_ "time/tzdata" // the container image has no time zone database

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/archive"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/fetch"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbboards"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbstada"
	"github.com/k1tesurfen/gleisgeist/internal/source/vvsefa"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/store"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: gleisgeist [-config file] <command>

Commands:
  run               run everything: migrations, collector, analysis and API (long-running)
  migrate up        apply pending database migrations
  migrate status    show the state of all migrations
  stations sync     load config/stations.yaml into the database, enriched from DB StaDa
  reprocess         rebuild all normalized tables from the raw archive
  replay            print the status (Hbf stress, corridor) for a past period from the archive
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
		if errors.Is(err, context.Canceled) {
			slog.Info("stopped")
			return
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
	case cmd[0] == "run" && len(cmd) == 1:
		return runAll(ctx, cfg)
	case cmd[0] == "migrate" && len(cmd) == 2:
		if err := cfg.RequireDatabase(); err != nil {
			return err
		}
		return store.Migrate(ctx, cfg.DatabaseURL, cmd[1], os.Stdout)
	case cmd[0] == "stations" && len(cmd) == 2 && cmd[1] == "sync":
		pool, err := openDB(ctx, cfg, true)
		if err != nil {
			return err
		}
		defer pool.Close()
		return syncStations(ctx, cfg, pool)
	case cmd[0] == "reprocess":
		return reprocessCmd(ctx, cfg, cmd[1:])
	case cmd[0] == "replay":
		return replayCmd(ctx, cfg, cmd[1:])
	default:
		fs.Usage()
		return flag.ErrHelp
	}
}

// openDB connects and, when needed, checks the DB API credentials.
func openDB(ctx context.Context, cfg *config.Config, needDBAPI bool) (*pgxpool.Pool, error) {
	errs := []error{cfg.RequireDatabase()}
	if needDBAPI {
		errs = append(errs, cfg.RequireDBCredentials())
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return store.Open(ctx, cfg.DatabaseURL)
}

func fetchClient(cfg *config.Config, source string, pool *pgxpool.Pool, minInterval config.Duration) *fetch.Client {
	return &fetch.Client{
		Source:      source,
		HTTP:        &http.Client{Timeout: cfg.HTTP.Timeout.D()},
		UserAgent:   cfg.HTTP.UserAgent + " gleisgeist/" + version,
		MinInterval: minInterval.D(),
		Recorder:    archive.New(pool),
	}
}

func stadaClient(cfg *config.Config, pool *pgxpool.Pool) *dbstada.Client {
	return &dbstada.Client{
		BaseURL: cfg.Sources.DB.BaseURL, ClientID: cfg.DBClientID, APIKey: cfg.DBAPIKey,
		Fetch: fetchClient(cfg, dbstada.Source, pool, cfg.Sources.DB.MinInterval),
	}
}

func boardsClient(cfg *config.Config, pool *pgxpool.Pool) *dbboards.Client {
	return &dbboards.Client{
		BaseURL: cfg.Sources.DB.BaseURL, ClientID: cfg.DBClientID, APIKey: cfg.DBAPIKey,
		Fetch: fetchClient(cfg, dbboards.Source, pool, cfg.Sources.DB.MinInterval),
	}
}

func vvsClient(cfg *config.Config, pool *pgxpool.Pool) *vvsefa.Client {
	return &vvsefa.Client{
		BaseURL: cfg.Sources.VVS.BaseURL,
		Fetch:   fetchClient(cfg, vvsefa.Source, pool, cfg.Sources.VVS.MinInterval),
	}
}

func syncStations(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) error {
	scope, err := config.LoadScope(cfg.StationsFile)
	if err != nil {
		return err
	}
	rows, err := stations.Resolve(ctx, scope, stadaClient(cfg, pool))
	if err != nil {
		return err
	}
	if err := stations.Upsert(ctx, pool, rows); err != nil {
		return err
	}
	slog.Info("stations synced", "count", len(rows))
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
