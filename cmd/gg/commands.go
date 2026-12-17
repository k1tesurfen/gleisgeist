package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

func cmdBoard(ctx context.Context, c *client, args []string) error {
	fs := flag.NewFlagSet("board", flag.ContinueOnError)
	arrivals := fs.Bool("arrivals", false, "arrivals instead of departures")
	minutes := fs.Int("minutes", 60, "time span")
	typ := fs.String("type", "", "only this transport type (e.g. REGIONAL_TRAIN, CITY_TRAIN, STADTBAHN)")
	station, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if station == "" {
		return errors.New("usage: gg board STATION [--arrivals] [--minutes N] [--type T]")
	}
	kind := "D"
	if *arrivals {
		kind = "A"
	}
	var r struct {
		Events []event `json:"events"`
	}
	if err := c.get(ctx, "/departures"+q("station", station, "kind", kind, "minutes", strconv.Itoa(*minutes), "type", *typ), &r); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PLAN\tNOW\tDELAY\tLINE\tNUMBER\tPLATFORM\tINFO\tJOURNEY")
	for _, e := range r.Events {
		d, rt := e.delayMin()
		delay := ""
		if rt {
			delay = fmt.Sprintf("%+d", d)
		}
		info := ""
		if e.Cancelled {
			info = "CANCELLED"
		} else if len(e.CauseCodes) > 0 {
			info = fmt.Sprintf("causes %v", e.CauseCodes)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.Sched.Local().Format("15:04"), e.RT.Local().Format("15:04"), delay,
			e.Line, e.Number, e.Platform, info, e.JourneyID)
	}
	return tw.Flush()
}

func cmdTrain(ctx context.Context, c *client, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: gg train JOURNEY_ID (see the JOURNEY column of gg board)")
	}
	var r struct {
		Journey struct {
			Line, Number, Operator, Origin, Destination string
		} `json:"journey"`
		Stops   []map[string]any `json:"stops"`
		History []map[string]any `json:"history"`
	}
	if err := c.get(ctx, "/journeys/"+url.PathEscape(args[0]), &r); err != nil {
		return err
	}
	j := r.Journey
	fmt.Printf("%s %s (%s)  %s -> %s\n\n", j.Line, j.Number, j.Operator, j.Origin, j.Destination)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "STATION\tKIND\tPLAN\tNOW\tDELAY\tTYPE\tPLATFORM\tCANCELLED\tCAUSES")
	for _, s := range r.Stops {
		station := str(s["station_key"])
		if station == "" {
			station = str(s["stop"])
		}
		delay := ""
		if d, ok := s["delay_s"].(float64); ok {
			delay = fmt.Sprintf("%+d", int(d/60))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%v\t%v\n", station, str(s["kind"]), clock(s["sched"]), clock(s["rt"]), delay,
			str(s["time_type"]), str(s["platform_rt"]), s["cancelled"], s["cause_codes"])
	}
	tw.Flush()
	fmt.Printf("\n%d recorded changes. First and last:\n", len(r.History))
	for i, h := range r.History {
		if i < 3 || i >= len(r.History)-3 {
			fmt.Printf("  %s  %s %s -> %s (%s)\n", clock(h["seen_at"]), str(h["stop"]), str(h["kind"]), clock(h["rt"]), str(h["time_type"]))
		} else if i == 3 {
			fmt.Println("  ...")
		}
	}
	return nil
}

func cmdRoute(ctx context.Context, c *client, args []string) error {
	fs := flag.NewFlagSet("route", flag.ContinueOnError)
	bus := fs.Bool("bus", false, "allow buses")
	walk := fs.Int("walk", 0, "minutes to the platform")
	if len(args) < 2 {
		return errors.New("usage: gg route FROM TO [--walk N] [--bus]")
	}
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	var p plan
	b := ""
	if *bus {
		b = "1"
	}
	if err := c.get(ctx, "/route"+q("from", args[0], "to", args[1], "walk", strconv.Itoa(*walk), "bus", b), &p); err != nil {
		return err
	}
	fmt.Print(renderPlan(&p, time.Now(), false))
	return nil
}

func cmdLog(ctx context.Context, c *client, args []string) error {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	station := fs.String("station", "", "station key")
	note := fs.String("note", "", "free text")
	journey := fs.String("journey", "", "journey id")
	direction := fs.String("direction", "", "to_work or to_home (default: from the travel windows)")
	typ, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	if typ == "" {
		var r struct {
			Types []string `json:"types"`
		}
		_ = c.get(ctx, "/events?limit=1", &r)
		return fmt.Errorf("usage: gg log TYPE [--station S] [--note TEXT]; types: %s", strings.Join(r.Types, ", "))
	}
	body := map[string]any{"type": typ}
	if *station != "" {
		body["station"] = *station
	}
	if *note != "" {
		body["note"] = *note
	}
	if *journey != "" {
		body["journey_id"] = *journey
	}
	if *direction != "" {
		body["direction"] = *direction
	}
	var r struct {
		ID int64     `json:"id"`
		At time.Time `json:"at"`
	}
	if err := c.post(ctx, "/events", body, &r); err != nil {
		return err
	}
	fmt.Printf("logged %s at %s (#%d)\n", typ, r.At.Local().Format("15:04:05"), r.ID)
	return nil
}

func cmdStats(ctx context.Context, c *client, args []string) error {
	which := "causes"
	if len(args) > 0 {
		which, args = args[0], args[1:]
	}
	var kv []string
	for _, a := range args {
		k, v, ok := strings.Cut(a, "=")
		if !ok {
			return fmt.Errorf("stats: expected key=value, got %q", a)
		}
		kv = append(kv, k, v)
	}
	var r struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := c.get(ctx, "/stats/"+which+q(kv...), &r); err != nil {
		return err
	}
	if len(r.Rows) == 0 {
		fmt.Println("no data yet")
		return nil
	}
	var cols []string
	for k := range r.Rows[0] {
		cols = append(cols, k)
	}
	sort.Strings(cols)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.ToUpper(strings.Join(cols, "\t")))
	for _, row := range r.Rows {
		vals := make([]string, len(cols))
		for i, col := range cols {
			vals[i] = str(row[col])
		}
		fmt.Fprintln(tw, strings.Join(vals, "\t"))
	}
	return tw.Flush()
}

func cmdHealth(ctx context.Context, c *client) error {
	var r struct {
		Status      string           `json:"status"`
		Version     string           `json:"version"`
		FailingJobs int              `json:"failing_jobs"`
		Sources     []map[string]any `json:"sources"`
		Jobs        []struct {
			Job         string     `json:"job"`
			Interval    string     `json:"interval"`
			LastError   string     `json:"last_error"`
			Failures    int        `json:"consecutive_failures"`
			Boosted     bool       `json:"boosted"`
			LastSuccess time.Time  `json:"last_success"`
			PausedUntil *time.Time `json:"paused_until"`
		} `json:"jobs"`
	}
	if err := c.get(ctx, "/health", &r); err != nil {
		return err
	}
	fmt.Printf("%s  version %s  failing jobs %d\n\n", style(strings.ToUpper(r.Status), levelColor(map[string]string{"ok": "ok"}[r.Status])), r.Version, r.FailingJobs)
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SOURCE\tENDPOINT\tREQUESTS 1H\tFAILED\tAVG MS\tLAST SUCCESS")
	for _, s := range r.Sources {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", str(s["source"]), str(s["endpoint"]), str(s["requests_1h"]), str(s["failed_1h"]), str(s["avg_ms"]), clock(s["last_success"]))
	}
	tw.Flush()
	paused := 0
	var until time.Time
	for _, j := range r.Jobs {
		if j.PausedUntil != nil {
			paused++
			until = *j.PausedUntil
		}
	}
	if paused > 0 {
		fmt.Printf("\n  quiet hours: %d of %d jobs paused until %s\n", paused, len(r.Jobs), until.Local().Format("15:04"))
	}
	for _, j := range r.Jobs {
		if j.Failures > 0 || j.Boosted {
			fmt.Printf("  %s every %s boosted=%v failures=%d %s\n", j.Job, j.Interval, j.Boosted, j.Failures, j.LastError)
		}
	}
	return nil
}

func cmdStations(ctx context.Context, c *client) error {
	var r struct {
		Stations []struct {
			Key, Name string
			Tiers     []string
		} `json:"stations"`
		Home, Work string
		WorkLeave  string `json:"work_leave"`
	}
	if err := c.get(ctx, "/stations", &r); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, s := range r.Stations {
		mark := ""
		switch s.Key {
		case r.Home:
			mark = "home"
		case r.Work:
			mark = "work (arrive)"
			if r.WorkLeave == r.Work {
				mark = "work"
			}
		case r.WorkLeave:
			mark = "work (leave)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Key, s.Name, strings.Join(s.Tiers, ","), mark)
	}
	return tw.Flush()
}

// --- helpers ---

func firstArg(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func clock(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.Local().Format("15:04")
}

// mss formats seconds as m:ss.
func mss(sec int) string { return fmt.Sprintf("%d:%02d", sec/60, sec%60) }

func cmdWalks(ctx context.Context, c *client, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "add":
			if len(args) < 4 {
				return errors.New("usage: gg walks add WALK normal|run SECONDS [NOTE]")
			}
			sec, err := strconv.Atoi(args[3])
			if err != nil {
				return fmt.Errorf("seconds: %w", err)
			}
			body := map[string]any{"pace": args[2], "seconds": sec}
			if len(args) > 4 {
				body["note"] = strings.Join(args[4:], " ")
			}
			var m struct {
				ID int64 `json:"id"`
			}
			if err := c.post(ctx, "/walks/"+url.PathEscape(args[1])+"/measurements", body, &m); err != nil {
				return err
			}
			fmt.Printf("stored measurement %d: %s %s %s\n", m.ID, args[1], args[2], mss(sec))
			return nil
		case "rm":
			if len(args) < 2 {
				return errors.New("usage: gg walks rm ID")
			}
			if err := c.delete(ctx, "/walk-measurements/"+url.PathEscape(args[1])); err != nil {
				return err
			}
			fmt.Println("deleted")
			return nil
		default:
			return fmt.Errorf("walks: unknown subcommand %q (add, rm)", args[0])
		}
	}
	type times struct {
		NormalS int `json:"normal_s"`
		RunS    int `json:"run_s"`
	}
	var r struct {
		Items []struct {
			ID        string `json:"id"`
			Label     string `json:"label"`
			Estimate  times  `json:"estimate"`
			Effective times  `json:"effective"`
			Measured  struct {
				NormalCount int `json:"normal_count"`
				RunCount    int `json:"run_count"`
			} `json:"measured"`
		} `json:"items"`
		Measurements []struct {
			ID      int64     `json:"id"`
			Walk    string    `json:"walk"`
			Pace    string    `json:"pace"`
			Seconds int       `json:"seconds"`
			At      time.Time `json:"at"`
		} `json:"measurements"`
	}
	if err := c.get(ctx, "/walks", &r); err != nil {
		return err
	}
	src := func(n int) string {
		if n == 0 {
			return "estimate"
		}
		return fmt.Sprintf("measured %dx", n)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WALK\tWALKING\t\tRUNNING\t\tDESCRIPTION")
	for _, it := range r.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.ID, mss(it.Effective.NormalS), src(it.Measured.NormalCount),
			mss(it.Effective.RunS), src(it.Measured.RunCount), it.Label)
	}
	tw.Flush()
	if len(r.Measurements) > 0 {
		fmt.Println("\nlatest measurements:")
		for i, m := range r.Measurements {
			if i == 10 {
				break
			}
			fmt.Printf("  %d  %s  %s %s %s\n", m.ID, m.At.Local().Format("02.01. 15:04"), m.Walk, m.Pace, mss(m.Seconds))
		}
	}
	return nil
}
