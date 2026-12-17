// Package collector polls the external sources on a schedule: DB OpenBoards for every DB station in
// the scope, the VVS departure monitor for Stadtbahn stops, and the VVS disruption feed. Every
// response is archived by the fetch layer, parsed and ingested.
package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/events"
	"github.com/k1tesurfen/gleisgeist/internal/ingest"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbboards"
	"github.com/k1tesurfen/gleisgeist/internal/source/vvsefa"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
)

// boostWindows are the board windows fetched while a station is boosted (hot mode): just around now.
var boostWindows = []int{-30, 0}

// Collector runs the polling jobs.
type Collector struct {
	Config   *config.Config
	Stations []stations.Info
	Boards   *dbboards.Client
	VVS      *vvsefa.Client
	Writer   *ingest.Writer
	Bus      *events.Bus
	Now      func() time.Time

	mu         sync.Mutex
	boostUntil map[string]time.Time
	boostCh    chan struct{} // closed and replaced whenever a boost starts
	health     map[string]*JobHealth
}

// JobHealth is the state of one polling job.
type JobHealth struct {
	Job         string    `json:"job"`
	Source      string    `json:"source"`
	Station     string    `json:"station,omitempty"`
	Interval    string    `json:"interval"`
	Boosted     bool      `json:"boosted"`
	Runs        int       `json:"runs"`
	Failures    int       `json:"consecutive_failures"`
	LastRun     time.Time `json:"last_run"`
	LastSuccess time.Time `json:"last_success"`
	LastError   string    `json:"last_error,omitempty"`
	LastNew     int       `json:"last_new_events"`
	LastChanged int       `json:"last_changed_events"`
	// PausedUntil is set while the job sleeps through quiet hours.
	PausedUntil *time.Time `json:"paused_until,omitempty"`
}

type job struct {
	name     string
	source   string
	station  string
	run      func(ctx context.Context, boosted bool) (ingest.Stats, error)
	interval func(now time.Time, boosted bool) time.Duration
}

func (c *Collector) now() time.Time {
	if c.Now != nil {
		return c.Now().In(c.Config.Location)
	}
	return time.Now().In(c.Config.Location)
}

// Boost puts the given stations into hot mode for the configured duration (or extends it).
func (c *Collector) Boost(stationKeys []string) {
	until := c.now().Add(c.Config.Collector.Boost.Duration.D())
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.boostUntil == nil {
		c.boostUntil = map[string]time.Time{}
	}
	started := false
	for _, k := range stationKeys {
		if c.boostUntil[k].Before(c.now()) {
			started = true
		}
		if until.After(c.boostUntil[k]) {
			c.boostUntil[k] = until
		}
	}
	if started && c.boostCh != nil {
		close(c.boostCh)
		c.boostCh = make(chan struct{})
	}
}

func (c *Collector) boosted(station string) bool {
	if station == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.boostUntil[station].After(c.now())
}

func (c *Collector) boostSignal() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.boostCh
}

// Health returns a snapshot of all job states, sorted by job name.
func (c *Collector) Health() []JobHealth {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]JobHealth, 0, len(c.health))
	for _, h := range c.health {
		hc := *h
		hc.Boosted = c.boostUntil[h.Station].After(c.now())
		out = append(out, hc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Job < out[j].Job })
	return out
}

// Run starts all jobs and blocks until ctx is cancelled.
func (c *Collector) Run(ctx context.Context) error {
	jobs := c.jobs()
	if len(jobs) == 0 {
		return errors.New("collector: no jobs (empty station scope?)")
	}
	c.mu.Lock()
	c.health = map[string]*JobHealth{}
	c.boostCh = make(chan struct{})
	if c.boostUntil == nil {
		c.boostUntil = map[string]time.Time{}
	}
	for _, j := range jobs {
		c.health[j.name] = &JobHealth{Job: j.name, Source: j.source, Station: j.station}
	}
	c.mu.Unlock()

	slog.Info("collector started", "jobs", len(jobs))
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.loop(ctx, j)
		}()
	}
	wg.Wait()
	return ctx.Err()
}

func (c *Collector) loop(ctx context.Context, j job) {
	// Spread the first runs so the jobs don't start in lockstep.
	if !sleep(ctx, time.Duration(rand.Int64N(int64(10*time.Second))), nil) {
		return
	}
	for {
		if until, quiet := c.Config.Collector.QuietUntil(c.now()); quiet {
			c.pause(j, until)
			// Spread the restart again, like the first runs.
			wait := time.Until(until) + time.Duration(rand.Int64N(int64(10*time.Second)))
			if !sleep(ctx, wait, nil) {
				return
			}
			continue
		}
		boosted := c.boosted(j.station)
		start := c.now()
		st, err := j.run(ctx, boosted)
		if ctx.Err() != nil {
			return
		}
		interval := j.interval(c.now(), boosted)
		c.record(j, start, interval, st, err)
		if err == nil && (st.New > 0 || st.Changed > 0) {
			c.Bus.Publish()
		}
		wait := time.Until(start.Add(interval))
		if !sleep(ctx, wait, c.boostSignal()) {
			return
		}
	}
}

func (c *Collector) pause(j job, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.health[j.name]
	if h.PausedUntil == nil {
		slog.Debug("collector job paused for quiet hours", "job", j.name, "until", until)
	}
	h.PausedUntil = &until
}

func (c *Collector) record(j job, start time.Time, interval time.Duration, st ingest.Stats, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.health[j.name]
	h.PausedUntil = nil
	h.Runs++
	h.LastRun = start
	h.Interval = interval.String()
	if err != nil {
		h.Failures++
		h.LastError = err.Error()
		level := slog.LevelWarn
		if h.Failures >= 5 {
			level = slog.LevelError
		}
		slog.Log(context.Background(), level, "collector job failed", "job", j.name, "failures", h.Failures, "err", err)
		return
	}
	h.Failures = 0
	h.LastError = ""
	h.LastSuccess = start
	h.LastNew, h.LastChanged = st.New, st.Changed
}

// sleep waits d, returning early (true) on wake and false when ctx is done.
func sleep(ctx context.Context, d time.Duration, wake <-chan struct{}) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	case <-wake:
		return true
	}
}

// --- jobs ---

func (c *Collector) jobs() []job {
	var jobs []job
	for _, s := range c.Stations {
		if s.CoveredBy != "" {
			continue // its events come with another station's board
		}
		if s.EVA != 0 {
			tier, ok := c.mergeTiers(s.Tiers)
			if !ok {
				continue
			}
			for _, endpoint := range []string{dbboards.Departures, dbboards.Arrivals} {
				jobs = append(jobs, c.boardJob(s, endpoint, tier))
			}
		} else if s.IFOPT != "" {
			jobs = append(jobs, c.vvsDeparturesJob(s))
		}
	}
	jobs = append(jobs, c.vvsDisruptionsJob())
	return jobs
}

// mergeTiers combines the settings of all tiers of a station: fastest intervals, all windows.
func (c *Collector) mergeTiers(tiers []string) (config.DBTier, bool) {
	var out config.DBTier
	found := false
	for _, name := range tiers {
		t, ok := c.Config.Collector.DBTiers[name]
		if !ok {
			continue
		}
		if !found || t.High < out.High {
			out.High = t.High
		}
		if !found || t.Low < out.Low {
			out.Low = t.Low
		}
		for _, w := range t.Windows {
			if !slices.Contains(out.Windows, w) {
				out.Windows = append(out.Windows, w)
			}
		}
		found = true
	}
	slices.Sort(out.Windows)
	return out, found
}

func (c *Collector) boardJob(s stations.Info, endpoint string, tier config.DBTier) job {
	return job{
		name:    fmt.Sprintf("db/%s/%s", s.Key, endpoint),
		source:  dbboards.Source,
		station: s.Key,
		interval: func(now time.Time, boosted bool) time.Duration {
			if boosted {
				return c.Config.Collector.Boost.Interval.D()
			}
			return tier.Pick(&c.Config.Collector, now)
		},
		run: func(ctx context.Context, boosted bool) (ingest.Stats, error) {
			windows := tier.Windows
			if boosted {
				windows = boostWindows
			}
			base := c.now().Truncate(time.Minute)
			var total ingest.Stats
			var errs []error
			for _, off := range windows {
				seen := c.now()
				body, err := c.Boards.Board(ctx, endpoint, dbboards.NewRequest(s.EVA, base.Add(time.Duration(off)*time.Minute)))
				if err != nil {
					errs = append(errs, err)
					continue
				}
				b, err := dbboards.Parse(body, endpoint, seen)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				st, err := c.Writer.Write(ctx, b)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				total = add(total, st)
			}
			return total, errors.Join(errs...)
		},
	}
}

func (c *Collector) vvsDeparturesJob(s stations.Info) job {
	return job{
		name:    fmt.Sprintf("vvs/%s/departures", s.Key),
		source:  vvsefa.Source,
		station: s.Key,
		interval: func(now time.Time, boosted bool) time.Duration {
			if boosted {
				return c.Config.Collector.Boost.Interval.D()
			}
			return c.Config.Collector.VVSDepartures.Pick(&c.Config.Collector, now)
		},
		run: func(ctx context.Context, _ bool) (ingest.Stats, error) {
			seen := c.now()
			body, err := c.VVS.Departures(ctx, s.IFOPT, 60)
			if err != nil {
				return ingest.Stats{}, err
			}
			b, err := vvsefa.ParseDepartures(body, seen, c.Config.Location)
			if err != nil {
				return ingest.Stats{}, err
			}
			return c.Writer.Write(ctx, b)
		},
	}
}

func (c *Collector) vvsDisruptionsJob() job {
	return job{
		name:   "vvs/disruptions",
		source: vvsefa.Source,
		interval: func(time.Time, bool) time.Duration {
			return c.Config.Collector.VVSDisruptions.D()
		},
		run: func(ctx context.Context, _ bool) (ingest.Stats, error) {
			seen := c.now()
			body, err := c.VVS.Disruptions(ctx)
			if err != nil {
				return ingest.Stats{}, err
			}
			b, err := vvsefa.ParseDisruptions(body, seen)
			if err != nil {
				return ingest.Stats{}, err
			}
			return c.Writer.Write(ctx, b)
		},
	}
}

func add(a, b ingest.Stats) ingest.Stats {
	return ingest.Stats{Events: a.Events + b.Events, New: a.New + b.New, Changed: a.Changed + b.Changed}
}
