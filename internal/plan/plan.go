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
)

// Planner answers routing questions.
type Planner struct {
	Config   *config.Config
	Profile  *config.Profile
	Stations []stations.Info
}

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
	n := p.network(evs, req.AllowBus)
	// The search starts when you can be on the platform.
	routes, dominated := n.Options(req.From, req.To, req.At.Add(walk), req.Max)
	return &Plan{
		From: req.From, To: req.To, At: req.At, WalkMin: int(walk / time.Minute),
		Options: router.Judge(routes, req.At, walk, dominated), Dominated: dominated, Conns: len(n.Conns),
	}, nil
}

func (p *Planner) network(evs []analyze.Event, allowBus bool) *router.Network {
	rev := make([]router.StopEvent, 0, len(evs))
	for _, e := range evs {
		rev = append(rev, router.StopEvent{
			JourneyID: e.JourneyID, Station: e.StationKey, Kind: e.Kind, Sched: e.Sched, RT: e.RT,
			RealTime: e.TimeType != "SCHEDULE", Cancelled: e.Cancelled, Platform: e.Platform,
			Line: e.Line, Number: e.Number, Type: e.Type,
		})
	}
	var links []router.Link
	for _, f := range p.Config.Network.Footpaths {
		links = append(links, router.Link{From: f.From, To: f.To, Duration: f.Walk.D(), Label: "walk"})
	}
	for _, f := range p.Config.Network.FrequencyLinks {
		links = append(links, router.Link{From: f.From, To: f.To, Duration: f.Ride.D() + f.Headway.D(), Estimate: true, Label: f.Label})
	}
	transfer := map[string]time.Duration{}
	for k, v := range p.Config.Network.Transfer {
		transfer[k] = v.D()
	}
	n := router.NewNetwork(router.BuildConns(rev), links, transfer, p.Config.Network.DefaultTransfer.D())
	if !allowBus {
		n.Exclude = func(c *router.Conn) bool { return c.Type == "BUS" }
	}
	return n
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
