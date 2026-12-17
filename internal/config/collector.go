package config

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Collector configures what is polled how often.
type Collector struct {
	// HighWindows are local-time ranges ("05:30-10:30") on weekdays with high-frequency polling.
	HighWindows []string `yaml:"high_windows"`
	// QuietHours are local-time ranges ("01:00-04:00"), every day, in which nothing is polled: the
	// sources return unusable data at night. Hot mode does not override them.
	QuietHours []string `yaml:"quiet_hours"`
	// DB OpenBoards polling per station tier.
	DBTiers map[string]DBTier `yaml:"db_tiers"`
	// VVS departure monitor polling for Stadtbahn stops and the VVS disruption feed.
	VVSDepartures  Interval `yaml:"vvs_departures"`
	VVSDisruptions Duration `yaml:"vvs_disruptions"`
	// Boost is the hot mode: faster polling of the stations of a live session.
	Boost struct {
		Interval Duration `yaml:"interval"`
		Duration Duration `yaml:"duration"`
	} `yaml:"boost"`

	windows []clockRange
	quiet   []clockRange
}

// Interval is a pair of polling intervals inside and outside the high windows.
type Interval struct {
	High Duration `yaml:"high"`
	Low  Duration `yaml:"low"`
}

// DBTier configures OpenBoards polling for one station tier.
type DBTier struct {
	Interval `yaml:",inline"`
	// Windows are the start offsets in minutes relative to now of the 30-minute board windows to fetch.
	// OpenBoards selects by planned time, so negative offsets catch delayed trains.
	Windows []int `yaml:"windows"`
}

type clockRange struct{ from, to int } // minutes since midnight, [from, to)

func (c *Collector) validate() error {
	var errs []error
	c.windows = nil
	for _, w := range c.HighWindows {
		r, err := parseClockRange(w)
		if err != nil {
			errs = append(errs, fmt.Errorf("high_windows: %w", err))
			continue
		}
		c.windows = append(c.windows, r)
	}
	c.quiet = nil
	for _, w := range c.QuietHours {
		r, err := parseClockRange(w)
		if err != nil {
			errs = append(errs, fmt.Errorf("quiet_hours: %w", err))
			continue
		}
		c.quiet = append(c.quiet, r)
	}
	for name, t := range c.DBTiers {
		if !validTiers[name] {
			errs = append(errs, fmt.Errorf("db_tiers: unknown tier %q", name))
		}
		if t.High <= 0 || t.Low <= 0 || len(t.Windows) == 0 {
			errs = append(errs, fmt.Errorf("db_tiers.%s: high, low and windows are required", name))
		}
	}
	return errors.Join(errs...)
}

// IsHigh reports whether t falls into a high-frequency window (weekdays only).
func (c *Collector) IsHigh(t time.Time) bool {
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	for _, r := range c.windows {
		if m >= r.from && m < r.to {
			return true
		}
	}
	return false
}

// QuietUntil reports whether t falls into quiet hours and, if so, when they end (in t's location).
func (c *Collector) QuietUntil(t time.Time) (time.Time, bool) {
	m := t.Hour()*60 + t.Minute()
	for _, r := range c.quiet {
		if m >= r.from && m < r.to {
			y, mo, d := t.Date()
			return time.Date(y, mo, d, r.to/60, r.to%60, 0, 0, t.Location()), true
		}
	}
	return time.Time{}, false
}

// Pick returns the interval for time t.
func (i Interval) Pick(c *Collector, t time.Time) time.Duration {
	if c.IsHigh(t) {
		return i.High.D()
	}
	return i.Low.D()
}

func parseClockRange(s string) (clockRange, error) {
	from, to, ok := strings.Cut(s, "-")
	if !ok {
		return clockRange{}, fmt.Errorf("window %q: want HH:MM-HH:MM", s)
	}
	f, err1 := parseClock(from)
	e, err2 := parseClock(to)
	if err := errors.Join(err1, err2); err != nil {
		return clockRange{}, fmt.Errorf("window %q: %w", s, err)
	}
	if e <= f {
		return clockRange{}, fmt.Errorf("window %q: end before start", s)
	}
	return clockRange{f, e}, nil
}

func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Server configures the HTTP API.
type Server struct {
	// Listen is the listen address. In Docker this is 0.0.0.0:8080 and the host port binding decides
	// who can reach it (see deploy/docker-compose.yml).
	Listen string `yaml:"listen"`
}

// Network configures the router's walks: transfer times within a station, footpaths between stations,
// and estimated frequent services. Every walk has two paces: normal and run. The values here are
// estimates; personal measurements (stored in the database, see internal/walks) replace them.
type Network struct {
	// Transfers are minimum times between arriving with one train and departing with another at the
	// same station. The most specific matching rule wins (see TransferRule).
	Transfers []TransferRule `yaml:"transfers"`
	// Footpaths connect stations that are separate stops, e.g. Stuttgart Hbf and the Stadtbahn stop.
	Footpaths []Footpath `yaml:"footpaths"`
	// FrequencyLinks estimate frequent services (the Stadtbahn) beyond the real-time horizon: ride time
	// plus a full headway of waiting.
	FrequencyLinks []FrequencyLink `yaml:"frequency_links"`
}

// TransferRule is a minimum transfer time. Without station it applies at every station; without
// platforms to every pair of platforms. Platforms lists two groups: arriving at one group and
// departing from the other (either way round). SamePlatform matches arrival and departure at the same
// platform. Specificity: platforms > same platform > station > none.
type TransferRule struct {
	ID           string     `yaml:"id"`
	Label        string     `yaml:"label"`
	Station      string     `yaml:"station"`
	Platforms    [][]string `yaml:"platforms"`
	SamePlatform bool       `yaml:"same_platform"`
	Normal       Duration   `yaml:"normal"`
	// Run is the time when running. Default: half of Normal.
	Run Duration `yaml:"run"`
}

// FrequencyLink is a frequent service between two stations, usable in both directions.
type FrequencyLink struct {
	From    string   `yaml:"from"`
	To      string   `yaml:"to"`
	Ride    Duration `yaml:"ride"`
	Headway Duration `yaml:"headway"`
	Label   string   `yaml:"label"`
}

// Footpath is a walk between two stations, usable in both directions.
type Footpath struct {
	ID     string   `yaml:"id"`
	Label  string   `yaml:"label"`
	From   string   `yaml:"from"`
	To     string   `yaml:"to"`
	Normal Duration `yaml:"normal"`
	// Run is the time when running. Default: half of Normal.
	Run Duration `yaml:"run"`
}

// RunOr returns run, or half of normal when run is not set.
func RunOr(run, normal Duration) time.Duration {
	if run > 0 {
		return run.D()
	}
	return normal.D() / 2
}

func (n *Network) validate() error {
	var errs []error
	ids := map[string]bool{}
	check := func(id, what string, normal Duration) {
		if !keyPattern.MatchString(id) {
			errs = append(errs, fmt.Errorf("%s %q: id must be lowercase words joined by '-'", what, id))
		}
		if ids[id] {
			errs = append(errs, fmt.Errorf("%s %q: duplicate id", what, id))
		}
		ids[id] = true
		if normal <= 0 {
			errs = append(errs, fmt.Errorf("%s %q: normal time missing", what, id))
		}
	}
	general := 0
	for _, t := range n.Transfers {
		check(t.ID, "transfer", t.Normal)
		if t.Platforms != nil && len(t.Platforms) != 2 {
			errs = append(errs, fmt.Errorf("transfer %q: platforms needs exactly two groups", t.ID))
		}
		if t.Station == "" && t.Platforms == nil && !t.SamePlatform {
			general++
		}
	}
	if general != 1 {
		errs = append(errs, fmt.Errorf("transfers: need exactly one general rule (no station, platforms or same_platform), have %d", general))
	}
	for _, f := range n.Footpaths {
		check(f.ID, "footpath", f.Normal)
		if f.From == "" || f.To == "" {
			errs = append(errs, fmt.Errorf("footpath %q: from and to are required", f.ID))
		}
	}
	return errors.Join(errs...)
}
