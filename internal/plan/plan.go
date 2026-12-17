// Package plan builds the routing network from live (or replayed) data and answers route, advice and
// odyssey queries.
package plan

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/analyze"
	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/router"
	"github.com/k1tesurfen/gleisgeist/internal/stations"
	"github.com/k1tesurfen/gleisgeist/internal/walks"
)

// Planner answers routing questions.
type Planner struct {
	Config   *config.Config
	Profile  *config.Profile
	Stations []stations.Info
	// Walks resolves walking and transfer times (estimates plus personal measurements). Optional:
	// without it the configured estimates are used.
	Walks *walks.Store
}

// MaxRunOnly caps the extra options that only work when running.
const MaxRunOnly = 2

// Plan is the answer to a routing question.
type Plan struct {
	From      string          `json:"from"`
	To        string          `json:"to"`
	At        time.Time       `json:"at"`
	WalkMin   int             `json:"walk_to_platform_min"`
	Options   []router.Option `json:"options"`
	Dominated int             `json:"earlier_departures_not_faster"`
	Conns     int             `json:"network_connections"`
}

// Request is a routing question.
type Request struct {
	From, To string
	At       time.Time
	// Walk is the time from where you are to the platform. Negative means "use the profile".
	Walk     time.Duration
	Max      int
	AllowBus bool
}

// NetworkStations are the stations the router uses: everything but the full-run stations.
func (p *Planner) NetworkStations() []string {
	var keys []string
	for _, s := range p.Stations {
		for _, t := range s.Tiers {
			if t != config.TierFullRun {
				keys = append(keys, s.Key)
				break
			}
		}
	}
	return keys
}

func (p *Planner) known(key string) bool {
	return slices.Contains(p.NetworkStations(), key)
}

// Plan computes options for a request on a snapshot.
func (p *Planner) Plan(ctx context.Context, snap *analyze.Snapshot, req Request) (*Plan, error) {
	if !p.known(req.From) || !p.known(req.To) {
		return nil, fmt.Errorf("unknown station %q or %q (use a station key from /api/v1/stations)", req.From, req.To)
	}
	if req.Max <= 0 {
		req.Max = 4
	}
	walk := req.Walk
	if walk < 0 {
		walk = p.Profile.Walk(req.From)
	}
	evs, err := snap.Window(ctx, p.NetworkStations(), req.At.Add(-2*time.Hour), req.At.Add(4*time.Hour))
	if err != nil {
		return nil, err
	}
	n := p.network(ctx, evs, req.AllowBus)
	// The search starts when you can be on the platform.
	start := req.At.Add(walk)
	routes, dominated := n.Options(req.From, req.To, start, req.Max)
	// The same search at running pace finds connections that only work when running.
	n.Pace = router.Run
	fast, _ := n.Options(req.From, req.To, start, req.Max)
	routes = MergeRunOnly(routes, fast, MaxRunOnly)
	return &Plan{
		From: req.From, To: req.To, At: req.At, WalkMin: int(walk / time.Minute),
		Options: router.Judge(routes, req.At, walk, dominated), Dominated: dominated, Conns: len(n.Conns),
	}, nil
}

// MergeRunOnly adds up to max routes from fast (found at running pace) that need running and arrive
// earlier than every normal route leaving at about the same time or later (from RunLeaveTolerance
// before). Running only to leave a minute later for the same arrival is not worth an option.
// The result is ordered by departure.
func MergeRunOnly(normal, fast []*router.Route, max int) []*router.Route {
	out := slices.Clone(normal)
	added := 0
	for _, f := range fast {
		if added == max {
			break
		}
		if f.Pace != router.Run.String() {
			continue
		}
		beaten := false
		for _, r := range normal {
			if !r.LeaveAt.Before(f.LeaveAt.Add(-RunLeaveTolerance)) && !r.Arr.After(f.Arr) {
				beaten = true
				break
			}
		}
		if !beaten {
			out = append(out, f)
			added++
		}
	}
	slices.SortStableFunc(out, func(a, b *router.Route) int { return a.LeaveAt.Compare(b.LeaveAt) })
	return out
}

// RunLeaveTolerance: a normal route leaving up to this much earlier than a run-only route still
// counts as an alternative to it.
const RunLeaveTolerance = 2 * time.Minute

func (p *Planner) network(ctx context.Context, evs []analyze.Event, allowBus bool) *router.Network {
	rev := make([]router.StopEvent, 0, len(evs))
	for _, e := range evs {
		rev = append(rev, router.StopEvent{
			JourneyID: e.JourneyID, Station: e.StationKey, Kind: e.Kind, Sched: e.Sched, RT: e.RT,
			RealTime: e.TimeType != "SCHEDULE", Cancelled: e.Cancelled, Platform: e.Platform,
			Line: e.Line, Number: e.Number, Type: e.Type,
		})
	}
	ws := p.walkSet(ctx)
	n := router.NewNetwork(router.BuildConns(rev), ws.Links(), ws.Transfer)
	if !allowBus {
		n.Exclude = func(c *router.Conn) bool { return c.Type == "BUS" }
	}
	return n
}

func (p *Planner) walkSet(ctx context.Context) *walks.Set {
	if p.Walks != nil {
		return p.Walks.Current(ctx)
	}
	return walks.NewSet(p.Config.Network, nil)
}

// Endpoints returns origin and destination for a direction.
func (p *Planner) Endpoints(direction string) (from, to string, err error) {
	switch direction {
	case config.ToWork:
		return p.Profile.Home, p.Profile.Work, nil
	case config.ToHome:
		return p.Profile.Work, p.Profile.Home, nil
	}
	return "", "", fmt.Errorf("direction must be %s or %s", config.ToWork, config.ToHome)
}
