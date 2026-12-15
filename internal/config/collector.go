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
			errs = append(errs, err)
			continue
		}
		c.windows = append(c.windows, r)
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
		return clockRange{}, fmt.Errorf("high window %q: want HH:MM-HH:MM", s)
	}
	f, err1 := parseClock(from)
	e, err2 := parseClock(to)
	if err := errors.Join(err1, err2); err != nil {
		return clockRange{}, fmt.Errorf("high window %q: %w", s, err)
	}
	if e <= f {
		return clockRange{}, fmt.Errorf("high window %q: end before start", s)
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

// Network configures the router's footpaths and transfer times.
type Network struct {
	// DefaultTransfer is the minimum transfer time within a station.
	DefaultTransfer Duration `yaml:"default_transfer"`
	// Transfer overrides the minimum transfer time per station key.
	Transfer map[string]Duration `yaml:"transfer"`
	// Footpaths connect stations that are separate stops, e.g. Stuttgart Hbf and the Stadtbahn stop.
	Footpaths []Footpath `yaml:"footpaths"`
	// FrequencyLinks estimate frequent services (the Stadtbahn) beyond the real-time horizon: ride time
	// plus a full headway of waiting.
	FrequencyLinks []FrequencyLink `yaml:"frequency_links"`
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
	From string   `yaml:"from"`
	To   string   `yaml:"to"`
	Walk Duration `yaml:"walk"`
}
