package analyze

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Levels, ordered.
const (
	LevelUnknown  = "unknown"
	LevelOK       = "ok"
	LevelDegraded = "degraded"
	LevelBroken   = "broken"
)

var levelRank = map[string]int{LevelUnknown: 0, LevelOK: 1, LevelDegraded: 2, LevelBroken: 3}

// Worse returns the worse of two levels.
func Worse(a, b string) string {
	if levelRank[b] > levelRank[a] {
		return b
	}
	return a
}

// Severity of one departure for the stress index: 0 (on time) to 3 (cancelled or 30+ min late).
func Severity(e *Event) int {
	if e.Cancelled {
		return 3
	}
	d, ok := e.Delay()
	switch {
	case !ok:
		return 0
	case d >= 30*time.Minute:
		return 3
	case d >= 15*time.Minute:
		return 2
	case d >= 5*time.Minute:
		return 1
	}
	return 0
}

// Stress is the Hbf stress index.
type Stress struct {
	Level     string                `json:"level"`
	Index     float64               `json:"index"` // 0-10: 10 * sum(severity) / (3 * departures)
	Total     int                   `json:"departures"`
	Delayed   int                   `json:"delayed"`   // 5+ minutes
	Cancelled int                   `json:"cancelled"` //
	ByType    map[string]TypeStress `json:"by_type"`
}

// TypeStress is the stress per transport type (S-Bahn, regional, long distance).
type TypeStress struct {
	Total     int `json:"departures"`
	Delayed   int `json:"delayed"`
	Cancelled int `json:"cancelled"`
}

// Stress thresholds. Starting values; tune with replay (docs/DECISIONS.md).
const (
	stressMinDepartures = 5
	stressDegraded      = 2.0
	stressBroken        = 4.0
)

// ComputeStress scores departures (normally all Hbf departures planned within +-30 min).
func ComputeStress(deps []Event) Stress {
	s := Stress{Level: LevelUnknown, ByType: map[string]TypeStress{}}
	sum := 0
	for i := range deps {
		e := &deps[i]
		sev := Severity(e)
		sum += sev
		s.Total++
		t := s.ByType[e.Type]
		t.Total++
		if e.Cancelled {
			s.Cancelled++
			t.Cancelled++
		} else if sev >= 1 {
			s.Delayed++
			t.Delayed++
		}
		s.ByType[e.Type] = t
	}
	if s.Total == 0 {
		return s
	}
	s.Index = round1(10 * float64(sum) / float64(3*s.Total))
	switch {
	case s.Total < stressMinDepartures:
		s.Level = LevelUnknown
	case s.Index >= stressBroken:
		s.Level = LevelBroken
	case s.Index >= stressDegraded:
		s.Level = LevelDegraded
	default:
		s.Level = LevelOK
	}
	return s
}

// Corridor is the state of the trains on the commute corridor in one direction.
type Corridor struct {
	Level     string `json:"level"`
	Trains    int    `json:"trains"`
	Delayed   int    `json:"delayed"` // 5+ minutes
	Cancelled int    `json:"cancelled"`
	MedianMin int    `json:"median_delay_min"`
	MaxMin    int    `json:"max_delay_min"`
	Legs      []Leg  `json:"legs"`
}

// ComputeCorridor scores the corridor legs of one direction.
//
// Rules (starting values, tune with replay):
//   - broken:   2+ cancellations, or median delay >= 15 min, or (max delay >= 30 min and 2+ delayed)
//   - degraded: any cancellation, or median delay >= 5 min, or max delay >= 10 min
func ComputeCorridor(legs []Leg) Corridor {
	c := Corridor{Level: LevelUnknown, Legs: legs}
	var delays []int
	for i := range legs {
		l := &legs[i]
		c.Trains++
		if l.Cancelled() {
			c.Cancelled++
			continue
		}
		d := l.WorstDelay()
		delays = append(delays, d)
		if d >= 5 {
			c.Delayed++
		}
		c.MaxMin = max(c.MaxMin, d)
	}
	if c.Trains == 0 {
		return c
	}
	c.MedianMin = median(delays)
	switch {
	case c.Cancelled >= 2 || c.MedianMin >= 15 || (c.MaxMin >= 30 && c.Delayed >= 2):
		c.Level = LevelBroken
	case c.Cancelled >= 1 || c.MedianMin >= 5 || c.MaxMin >= 10:
		c.Level = LevelDegraded
	default:
		c.Level = LevelOK
	}
	return c
}

// Tram is the state of the Stadtbahn lines used for the last mile.
type Tram struct {
	Level     string   `json:"level"`
	Lines     []string `json:"lines"`
	Stop      string   `json:"stop,omitempty"` // the last-mile stop the lines were taken from
	Total     int      `json:"departures"`
	Delayed   int      `json:"delayed"` // 3+ minutes
	Cancelled int      `json:"cancelled"`
	MedianMin int      `json:"median_delay_min"`
}

// ComputeTram scores Stadtbahn departures. Trams run every few minutes, so thresholds are lower:
// broken with 3+ cancellations or median >= 10 min, degraded with any cancellation or median >= 3 min.
func ComputeTram(deps []Event, lines []string) Tram {
	t := Tram{Level: LevelUnknown, Lines: lines}
	var delays []int
	for i := range deps {
		e := &deps[i]
		if !slices.Contains(lines, e.Line) {
			continue
		}
		t.Total++
		if e.Cancelled {
			t.Cancelled++
			continue
		}
		d := e.DelayMin()
		delays = append(delays, d)
		if d >= 3 {
			t.Delayed++
		}
	}
	if t.Total == 0 {
		return t
	}
	t.MedianMin = median(delays)
	switch {
	case t.Cancelled >= 3 || t.MedianMin >= 10:
		t.Level = LevelBroken
	case t.Cancelled >= 1 || t.MedianMin >= 3:
		t.Level = LevelDegraded
	default:
		t.Level = LevelOK
	}
	return t
}

// Headline summarizes the worst legs of a corridor direction, e.g. "MEX18 +17, RE6 cancelled".
func Headline(c Corridor, limit int, loc *time.Location) string {
	type item struct {
		text  string
		score int
	}
	var items []item
	for i := range c.Legs {
		l := &c.Legs[i]
		name := l.Dep.Line
		if name == "" {
			name = l.Dep.Number
		}
		switch {
		case l.Cancelled():
			items = append(items, item{fmt.Sprintf("%s %s cancelled", name, l.Dep.Sched.In(loc).Format("15:04")), 1000})
		case l.WorstDelay() >= 5:
			items = append(items, item{fmt.Sprintf("%s %s +%d", name, l.Dep.Sched.In(loc).Format("15:04"), l.WorstDelay()), l.WorstDelay()})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
	var parts []string
	for i := 0; i < len(items) && i < limit; i++ {
		parts = append(parts, items[i].text)
	}
	return strings.Join(parts, ", ")
}

func median(v []int) int {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	return s[len(s)/2]
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

func itoa(i int) string     { return strconv.Itoa(i) }
func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) }
