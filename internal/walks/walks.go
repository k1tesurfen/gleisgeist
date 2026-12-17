// Package walks resolves walking and transfer times for the router: estimates from the network
// configuration, replaced by personal measurements where they exist.
//
// Every walk has an id (from the configuration) and two paces, normal and run. A measurement is a
// number of seconds for one walk and pace. The effective time is the median of the last five
// measurements, or the estimate when there are none.
package walks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/router"
)

// Kinds of walks.
const (
	KindTransfer = "transfer" // within a station, between two trains
	KindFootpath = "footpath" // between two stations
	KindDoor     = "door"     // between your door (home or office) and a platform, from the profile
)

// Door is a walk between a door and a platform. Door walks are personal: they come from the profile,
// never from the public configuration.
type Door struct {
	ID      string
	Label   string
	Station string
	Normal  time.Duration
}

// DoorsFromProfile lists the door walks of the profile (walk_to_platform), ordered by station key.
// Their ids are "door-<station key>".
func DoorsFromProfile(p *config.Profile) []Door {
	var out []Door
	for key, d := range p.WalkToPlatform {
		door := p.Door(key)
		label := "Door to the platform"
		switch door {
		case "home":
			label = "Home door to the platform"
		case "office":
			label = "Office door to the platform"
		}
		out = append(out, Door{ID: "door-" + key, Label: label, Station: key, Normal: d.D()})
	}
	slices.SortFunc(out, func(a, b Door) int { return strings.Compare(a.Station, b.Station) })
	return out
}

// Lastn is how many recent measurements per walk and pace make up the effective time.
const Lastn = 5

// Times in seconds per pace.
type Times struct {
	NormalS int `json:"normal_s"`
	RunS    int `json:"run_s"`
}

// Measured summarizes the personal measurements of a walk. Nil seconds mean no measurement.
type Measured struct {
	NormalS     *int `json:"normal_s"`
	RunS        *int `json:"run_s"`
	NormalCount int  `json:"normal_count"`
	RunCount    int  `json:"run_count"`
}

// Item is one walk as clients see it.
type Item struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Label        string     `json:"label"`
	Station      string     `json:"station,omitempty"`
	From         string     `json:"from,omitempty"`
	To           string     `json:"to,omitempty"`
	Platforms    [][]string `json:"platforms,omitempty"`
	SamePlatform bool       `json:"same_platform,omitempty"`
	Estimate     Times      `json:"estimate"`
	Measured     Measured   `json:"measured"`
	Effective    Times      `json:"effective"`
}

// Set is a resolved set of walks. It is immutable once built.
type Set struct {
	net    config.Network
	items  []Item
	byID   map[string]*Item
	doorOf map[string]string // station key -> door walk id
}

// NewSet resolves the configured walks and the door walks with the given measurements (may be nil).
func NewSet(net config.Network, doors []Door, measured map[string]Measured) *Set {
	s := &Set{net: net, byID: map[string]*Item{}, doorOf: map[string]string{}}
	for _, t := range net.Transfers {
		s.items = append(s.items, Item{
			ID: t.ID, Kind: KindTransfer, Label: t.Label, Station: t.Station, Platforms: t.Platforms,
			SamePlatform: t.SamePlatform,
			Estimate:     Times{NormalS: secs(t.Normal.D()), RunS: secs(config.RunOr(t.Run, t.Normal))},
		})
	}
	for _, f := range net.Footpaths {
		s.items = append(s.items, Item{
			ID: f.ID, Kind: KindFootpath, Label: f.Label, From: f.From, To: f.To,
			Estimate: Times{NormalS: secs(f.Normal.D()), RunS: secs(config.RunOr(f.Run, f.Normal))},
		})
	}
	for _, d := range doors {
		s.items = append(s.items, Item{
			ID: d.ID, Kind: KindDoor, Label: d.Label, Station: d.Station,
			Estimate: Times{NormalS: secs(d.Normal), RunS: secs(d.Normal / 2)},
		})
		s.doorOf[d.Station] = d.ID
	}
	for i := range s.items {
		it := &s.items[i]
		it.Measured = measured[it.ID]
		it.Effective = it.Estimate
		if v := it.Measured.NormalS; v != nil {
			it.Effective.NormalS = *v
		}
		if v := it.Measured.RunS; v != nil {
			it.Effective.RunS = *v
		}
		// Running is never slower than walking.
		it.Effective.RunS = min(it.Effective.RunS, it.Effective.NormalS)
		s.byID[it.ID] = it
	}
	return s
}

// Door returns the walking time (normal pace) between the door and the platform at a station, and
// whether there is a door walk for it.
func (s *Set) Door(station string) (time.Duration, bool) {
	id, ok := s.doorOf[station]
	if !ok {
		return 0, false
	}
	return s.time(id, router.Normal), true
}

// Items returns all walks: transfers, footpaths, then door walks, in configuration order.
func (s *Set) Items() []Item { return slices.Clone(s.items) }

// Has reports whether id names a walk.
func (s *Set) Has(id string) bool { return s.byID[id] != nil }

func (s *Set) time(id string, p router.Pace) time.Duration {
	it := s.byID[id]
	if it == nil {
		return 2 * time.Minute
	}
	if p == router.Run {
		return time.Duration(it.Effective.RunS) * time.Second
	}
	return time.Duration(it.Effective.NormalS) * time.Second
}

// Transfer is a router.TransferFunc: the most specific matching rule wins (platform groups, then same
// platform, then station, then the general rule).
func (s *Set) Transfer(p router.Pace, station, arrPlatform, depPlatform string) time.Duration {
	arr, dep := platform(arrPlatform), platform(depPlatform)
	best, score := "", -1
	for _, r := range s.net.Transfers {
		sc := 0
		if r.Station != "" {
			if r.Station != station {
				continue
			}
			sc++
		}
		if r.Platforms != nil {
			if arr == "" || dep == "" || !crosses(r.Platforms, arr, dep) {
				continue
			}
			sc += 4
		}
		if r.SamePlatform {
			if arr == "" || arr != dep {
				continue
			}
			sc += 2
		}
		if sc > score {
			best, score = r.ID, sc
		}
	}
	return s.time(best, p)
}

// Links returns the footpaths (both paces) and the estimated frequent services for the router.
func (s *Set) Links() []router.Link {
	var links []router.Link
	for _, f := range s.net.Footpaths {
		links = append(links, router.Link{From: f.From, To: f.To, Duration: s.time(f.ID, router.Normal),
			RunDuration: s.time(f.ID, router.Run), Label: "walk"})
	}
	for _, f := range s.net.FrequencyLinks {
		links = append(links, router.Link{From: f.From, To: f.To, Duration: f.Ride.D() + f.Headway.D(), Estimate: true, Label: f.Label})
	}
	return links
}

// platform normalizes a platform name to its number: the first word that starts with a digit
// ("5 E-G" -> "5", VVS "Gleis 3" -> "3"), else the whole name.
func platform(p string) string {
	for _, f := range strings.Fields(p) {
		if f[0] >= '0' && f[0] <= '9' {
			return f
		}
	}
	return strings.TrimSpace(p)
}

func crosses(groups [][]string, a, b string) bool {
	in := func(g []string, p string) bool { return slices.Contains(g, p) }
	return (in(groups[0], a) && in(groups[1], b)) || (in(groups[1], a) && in(groups[0], b))
}

func secs(d time.Duration) int { return int(d.Round(time.Second) / time.Second) }

// Measurement is one personal measurement.
type Measurement struct {
	ID      int64     `json:"id"`
	Walk    string    `json:"walk"`
	Pace    string    `json:"pace"`
	Seconds int       `json:"seconds"`
	Note    *string   `json:"note,omitempty"`
	At      time.Time `json:"at"`
}

// Store keeps the current Set, reloading measurements from the database when they change and at most
// once a minute otherwise.
type Store struct {
	Net   config.Network
	Doors []Door
	Pool  *pgxpool.Pool

	mu     sync.Mutex
	set    *Set
	loaded time.Time
}

// Errors of Add.
var (
	ErrUnknownWalk = errors.New("unknown walk")
	ErrInvalid     = errors.New("invalid measurement")
)

// Current returns the resolved walks. Without a database, or when loading fails, the estimates.
func (st *Store) Current(ctx context.Context) *Set {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.set != nil && time.Since(st.loaded) < time.Minute {
		return st.set
	}
	var measured map[string]Measured
	if st.Pool != nil {
		m, err := loadMeasured(ctx, st.Pool)
		if err != nil {
			slog.Warn("walk measurements not loaded, using estimates", "err", err)
		} else {
			measured = m
		}
	}
	st.set, st.loaded = NewSet(st.Net, st.Doors, measured), time.Now()
	return st.set
}

// Invalidate makes the next Current reload the measurements.
func (st *Store) Invalidate() {
	st.mu.Lock()
	st.set = nil
	st.mu.Unlock()
}

// Add stores a measurement.
func (st *Store) Add(ctx context.Context, m Measurement) (Measurement, error) {
	if !NewSet(st.Net, st.Doors, nil).Has(m.Walk) {
		return m, fmt.Errorf("%w %q", ErrUnknownWalk, m.Walk)
	}
	if m.Pace != "normal" && m.Pace != "run" {
		return m, fmt.Errorf("%w: pace must be normal or run", ErrInvalid)
	}
	if m.Seconds <= 0 || m.Seconds >= 3600 {
		return m, fmt.Errorf("%w: seconds must be between 1 and 3599", ErrInvalid)
	}
	if m.At.IsZero() {
		m.At = time.Now()
	}
	err := st.Pool.QueryRow(ctx, `INSERT INTO walk_measurement (walk, pace, seconds, note, at) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		m.Walk, m.Pace, m.Seconds, m.Note, m.At).Scan(&m.ID)
	if err == nil {
		st.Invalidate()
	}
	return m, err
}

// Delete removes a measurement. It reports whether it existed.
func (st *Store) Delete(ctx context.Context, id int64) (bool, error) {
	tag, err := st.Pool.Exec(ctx, `DELETE FROM walk_measurement WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	st.Invalidate()
	return tag.RowsAffected() > 0, nil
}

// Measurements lists the measurements, newest first; all walks when walk is empty.
func (st *Store) Measurements(ctx context.Context, walk string) ([]Measurement, error) {
	rows, err := st.Pool.Query(ctx, `SELECT id, walk, pace, seconds, note, at FROM walk_measurement
		WHERE $1 = '' OR walk = $1 ORDER BY at DESC LIMIT 500`, walk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Measurement{}
	for rows.Next() {
		var m Measurement
		if err := rows.Scan(&m.ID, &m.Walk, &m.Pace, &m.Seconds, &m.Note, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func loadMeasured(ctx context.Context, pool *pgxpool.Pool) (map[string]Measured, error) {
	rows, err := pool.Query(ctx, `SELECT walk, pace, seconds FROM (
			SELECT walk, pace, seconds, row_number() OVER (PARTITION BY walk, pace ORDER BY at DESC) AS rn
			FROM walk_measurement) m
		WHERE rn <= $1`, Lastn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	vals := map[string]map[string][]int{}
	for rows.Next() {
		var walk, pace string
		var sec int
		if err := rows.Scan(&walk, &pace, &sec); err != nil {
			return nil, err
		}
		if vals[walk] == nil {
			vals[walk] = map[string][]int{}
		}
		vals[walk][pace] = append(vals[walk][pace], sec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]Measured{}
	for walk, byPace := range vals {
		var m Measured
		if v := byPace["normal"]; len(v) > 0 {
			med := Median(v)
			m.NormalS, m.NormalCount = &med, len(v)
		}
		if v := byPace["run"]; len(v) > 0 {
			med := Median(v)
			m.RunS, m.RunCount = &med, len(v)
		}
		out[walk] = m
	}
	return out, nil
}

// Median of whole seconds; the mean of the middle two for an even count, rounded.
func Median(v []int) int {
	s := slices.Clone(v)
	sort.Ints(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2] + 1) / 2
}
