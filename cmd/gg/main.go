// Command gg is the Gleisgeist terminal client: status, notifications, live router, boards and stats.
// It only talks to the Gleisgeist API, never to DB or VVS directly.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

const usage = `gg - Gleisgeist terminal client

usage: gg [-server URL] <command> [args]

Commands:
  (none), status         one-line status plus details when something is off
  prompt                 ultra-short status for tmux, Starship or SketchyBar
  watch                  poll the pulse every minute and raise desktop notifications
    --install            install as a launchd agent (macOS) and start it
    --uninstall          remove the launchd agent
  home | work            live router towards home or work (full screen)
    --from STATION       start from another station (odyssey mode), e.g. --from esslingen
    --plain              print the current plan once instead of the live screen
    --bus                allow buses
  route FROM TO          route between two stations once
  board STATION          merged departure board (--arrivals, --minutes N)
  train JOURNEY_ID       one journey: every stop with delays, and the history of changes
  log TYPE               log an experience: boarded, arrived, cancelled, overcrowded, no_info, ...
    --station STATION --note TEXT
  stats [NAME] [key=value ...]
                         e.g. stats causes, stats commute direction=to_home hours=all
  walks                  walking and transfer times the router uses (estimate or measured)
  walks add WALK normal|run SECONDS [NOTE]
                         store a measurement, e.g. walks add klett-hbf-tief run 75
  walks rm ID            delete a measurement
  health                 collector and source health
  stations               list station keys

The server URL comes from -server, $GG_SERVER or the file ~/.config/gg/server (one line, e.g.
https://<server>.<tailnet>.ts.net:8443). Keep it out of any repository.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(2)
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		fmt.Fprintln(os.Stderr, "gg:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("gg", flag.ContinueOnError)
	server := fs.String("server", "", "Gleisgeist server URL")
	fs.Usage = func() { fmt.Fprint(fs.Output(), usage) }
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	cmd := "status"
	if len(rest) > 0 {
		cmd, rest = rest[0], rest[1:]
	}
	if cmd == "version" {
		fmt.Println(version)
		return nil
	}
	if cmd == "help" || cmd == "-h" {
		fs.Usage()
		return nil
	}
	c, err := newClient(*server)
	if err != nil {
		return err
	}
	switch cmd {
	case "status":
		return cmdStatus(ctx, c)
	case "prompt":
		return cmdPrompt(ctx, c)
	case "watch":
		return cmdWatch(ctx, c, rest)
	case "home", "work":
		return cmdLive(ctx, c, cmd, rest)
	case "route":
		return cmdRoute(ctx, c, rest)
	case "board":
		return cmdBoard(ctx, c, rest)
	case "train":
		return cmdTrain(ctx, c, rest)
	case "log":
		return cmdLog(ctx, c, rest)
	case "stats":
		return cmdStats(ctx, c, rest)
	case "walks":
		return cmdWalks(ctx, c, rest)
	case "health":
		return cmdHealth(ctx, c)
	case "stations":
		return cmdStations(ctx, c)
	}
	fs.Usage()
	return flag.ErrHelp
}

// client talks to the Gleisgeist API.
type client struct {
	base string
	http *http.Client
}

func newClient(server string) (*client, error) {
	if server == "" {
		server = os.Getenv("GG_SERVER")
	}
	if server == "" {
		if home, err := os.UserHomeDir(); err == nil {
			if b, err := os.ReadFile(filepath.Join(home, ".config", "gg", "server")); err == nil {
				server = strings.TrimSpace(string(b))
			}
		}
	}
	if server == "" {
		return nil, errors.New("no server configured: use -server, $GG_SERVER or ~/.config/gg/server")
	}
	return &client{base: strings.TrimRight(server, "/") + "/api/v1", http: &http.Client{Timeout: 20 * time.Second}}, nil
}

// get fetches path into v. A non-2xx response becomes an error with the server's message.
func (c *client) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, v)
}

func (c *client) post(ctx context.Context, path string, body, v any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, v)
}

func (c *client) delete(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.base+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, nil)
}

func (c *client) do(req *http.Request, v any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return fmt.Errorf("server: %s", e.Error)
		}
		return fmt.Errorf("server: HTTP %d", resp.StatusCode)
	}
	if v == nil {
		return nil
	}
	return json.Unmarshal(body, v)
}

func q(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}
