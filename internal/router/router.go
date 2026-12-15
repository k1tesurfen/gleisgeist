// Package router finds journeys on the commute network with the Connection Scan Algorithm (CSA).
//
// The network is small (corridor stations, Stuttgart Hbf, the Stadtbahn stops), so a query takes
// microseconds and can be re-run on every data change. Connections carry real-time times, so
// "catch-up" journeys (overtake a delayed train via another line) are found naturally.
package router

import (
	"slices"
	"sort"
	"time"
)

// Conn is one elementary connection: a vehicle going from one station to the next.
type Conn struct {
	Journey     string
	Line        string
	Number      string
	Type        string
	From, To    string // station keys
	Dep, Arr    time.Time
	DepSched    time.Time
	ArrSched    time.Time
	DepPlatform string
	RealTime    bool
}

// Link is a walk or an estimated frequent service between two stations.
type Link struct {
	From, To string
	Duration time.Duration
	// Estimate marks a frequent service (e.g. the Stadtbahn beyond the real-time horizon) rather than a
	// walk. Duration then includes a full headway of waiting.
	Estimate bool
	Label    string
}

// Network is the input of a query.
type Network struct {
	Conns           []Conn // sorted by Dep
	Links           map[string][]Link
	Transfer        map[string]time.Duration
	DefaultTransfer time.Duration
	// Exclude lines (e.g. buses) from routing.
	Exclude func(c *Conn) bool
}

// NewNetwork sorts connections and indexes links (both directions).
func NewNetwork(conns []Conn, links []Link, transfer map[string]time.Duration, def time.Duration) *Network {
	sort.SliceStable(conns, func(i, j int) bool { return conns[i].Dep.Before(conns[j].Dep) })
	n := &Network{Conns: conns, Links: map[string][]Link{}, Transfer: transfer, DefaultTransfer: def}
	for _, l := range links {
		n.Links[l.From] = append(n.Links[l.From], l)
		n.Links[l.To] = append(n.Links[l.To], Link{From: l.To, To: l.From, Duration: l.Duration, Estimate: l.Estimate, Label: l.Label})
	}
	return n
}

func (n *Network) transfer(st string) time.Duration {
	if d, ok := n.Transfer[st]; ok {
		return d
	}
	return n.DefaultTransfer
}

// Leg of a route.
type Leg struct {
	Kind        string    `json:"kind"` // "ride", "walk" or "estimate"
	Journey     string    `json:"journey,omitempty"`
	Line        string    `json:"line,omitempty"`
	Number      string    `json:"number,omitempty"`
	Type        string    `json:"type,omitempty"`
	From        string    `json:"from"`
	To          string    `json:"to"`
	Dep         time.Time `json:"dep"`
	Arr         time.Time `json:"arr"`
	DepSched    time.Time `json:"dep_sched,omitzero"`
	ArrSched    time.Time `json:"arr_sched,omitzero"`
	DepDelayMin int       `json:"dep_delay_min"`
	ArrDelayMin int       `json:"arr_delay_min"`
	Platform    string    `json:"platform,omitempty"`
	RealTime    bool      `json:"realtime"`
	Label       string    `json:"label,omitempty"`
	// SlackMin is the spare time before this leg after the minimum transfer time (rides after a transfer).
	SlackMin *int `json:"transfer_slack_min,omitempty"`
}

// Route is one way from origin to destination.
type Route struct {
	Legs      []Leg     `json:"legs"`
	LeaveAt   time.Time `json:"leave_at"` // when to leave the origin (first departure minus walks)
	Dep       time.Time `json:"dep"`      // first vehicle departure
	Arr       time.Time `json:"arr"`
	Transfers int       `json:"transfers"`
	MinSlack  *int      `json:"min_transfer_slack_min,omitempty"`
	Tight     bool      `json:"tight"`    // a transfer with less than 2 minutes of slack
	Estimate  bool      `json:"estimate"` // contains an estimated leg
}

type label struct {
	arr       time.Time
	byVehicle bool // arrived by a vehicle (a transfer is needed before boarding another)
	// how we got here
	conn     int    // index of the alighting connection, or -1
	board    int    // index of the boarding connection
	link     *Link  // set when reached by a link
	linkFrom string //
}

// Earliest finds the earliest arrival at to when being at from at time t.
func (n *Network) Earliest(from, to string, t time.Time) *Route {
	labels := map[string]*label{from: {arr: t, conn: -1}}
	boarded := map[string]int{} // journey -> boarding connection index
	n.relaxLinks(labels, from, t)

	for i := range n.Conns {
		c := &n.Conns[i]
		if c.Dep.Before(t) {
			continue
		}
		if l, ok := labels[to]; ok && c.Dep.After(l.arr) {
			break
		}
		if n.Exclude != nil && n.Exclude(c) {
			continue
		}
		_, onTrip := boarded[c.Journey]
		if !onTrip {
			l, ok := labels[c.From]
			if !ok {
				continue
			}
			ready := l.arr
			if l.byVehicle {
				ready = ready.Add(n.transfer(c.From))
			}
			if ready.After(c.Dep) {
				continue
			}
			boarded[c.Journey] = i
		}
		if l, ok := labels[c.To]; !ok || c.Arr.Before(l.arr) {
			labels[c.To] = &label{arr: c.Arr, byVehicle: true, conn: i, board: boarded[c.Journey]}
			n.relaxLinks(labels, c.To, c.Arr)
		}
	}
	if _, ok := labels[to]; !ok {
		return nil
	}
	return n.reconstruct(labels, from, to)
}

func (n *Network) relaxLinks(labels map[string]*label, st string, at time.Time) {
	n.relaxLinksDepth(labels, st, at, 0)
}

// relaxLinksDepth follows chains of links (e.g. a walk followed by an estimated tram), at most 3 deep.
func (n *Network) relaxLinksDepth(labels map[string]*label, st string, at time.Time, depth int) {
	if depth >= 3 {
		return
	}
	for i := range n.Links[st] {
		lk := &n.Links[st][i]
		arr := at.Add(lk.Duration)
		if lk.Estimate {
			arr = arr.Add(n.transfer(st))
		}
		if l, ok := labels[lk.To]; !ok || arr.Before(l.arr) {
			labels[lk.To] = &label{arr: arr, byVehicle: lk.Estimate, conn: -1, link: lk, linkFrom: st}
			n.relaxLinksDepth(labels, lk.To, arr, depth+1)
		}
	}
}

func (n *Network) reconstruct(labels map[string]*label, from, to string) *Route {
	var legs []Leg
	st := to
	for guard := 0; st != from && guard < 64; guard++ {
		l := labels[st]
		switch {
		case l.link != nil:
			kind := "walk"
			if l.link.Estimate {
				kind = "estimate"
			}
			start := l.arr.Add(-l.link.Duration)
			legs = append(legs, Leg{Kind: kind, From: l.linkFrom, To: st, Dep: start, Arr: l.arr, Label: l.link.Label})
			st = l.linkFrom
		case l.conn >= 0:
			b, a := &n.Conns[l.board], &n.Conns[l.conn]
			legs = append(legs, Leg{
				Kind: "ride", Journey: a.Journey, Line: a.Line, Number: a.Number, Type: a.Type,
				From: b.From, To: a.To, Dep: b.Dep, Arr: a.Arr, DepSched: b.DepSched, ArrSched: a.ArrSched,
				DepDelayMin: minutes(b.Dep.Sub(b.DepSched)), ArrDelayMin: minutes(a.Arr.Sub(a.ArrSched)),
				Platform: b.DepPlatform, RealTime: b.RealTime || a.RealTime,
			})
			st = b.From
		default:
			return nil
		}
	}
	slices.Reverse(legs)
	return finish(legs, n)
}

// finish computes the route summary. Walks before the first ride are scheduled to end at its departure.
func finish(legs []Leg, n *Network) *Route {
	r := &Route{Legs: legs}
	first := -1
	for i, l := range legs {
		if l.Kind == "ride" {
			first = i
			break
		}
	}
	if first > 0 {
		end := legs[first].Dep
		for i := first - 1; i >= 0; i-- {
			d := legs[i].Arr.Sub(legs[i].Dep)
			legs[i].Arr, legs[i].Dep = end, end.Add(-d)
			end = legs[i].Dep
		}
	}
	r.LeaveAt = legs[0].Dep
	r.Arr = legs[len(legs)-1].Arr
	if first >= 0 {
		r.Dep = legs[first].Dep
	} else {
		r.Dep = r.LeaveAt
	}
	var prevArr time.Time
	var prevStation string
	rides := 0
	for i := range legs {
		l := &legs[i]
		if l.Kind == "estimate" {
			r.Estimate = true
		}
		if l.Kind == "ride" {
			rides++
			if !prevArr.IsZero() {
				slack := minutes(l.Dep.Sub(prevArr) - n.transfer(prevStation))
				l.SlackMin = &slack
				if r.MinSlack == nil || slack < *r.MinSlack {
					r.MinSlack = &slack
				}
			}
		}
		if l.Kind == "ride" || l.Kind == "estimate" {
			prevArr, prevStation = l.Arr, l.To
		} else if !prevArr.IsZero() {
			// A walk between rides: the next ride's slack counts from the end of the walk, no transfer
			// time on top.
			prevArr, prevStation = l.Arr, ""
		}
	}
	if rides > 0 {
		r.Transfers = rides - 1
	}
	if r.MinSlack != nil && *r.MinSlack < 2 {
		r.Tight = true
	}
	return r
}

// Options returns up to max routes leaving from t on, each departing later than the previous one.
// A route is dropped when a later departure arrives at the same time or earlier (leaving earlier would
// not help); dominated counts the dropped routes.
func (n *Network) Options(from, to string, t time.Time, max int) (routes []*Route, dominated int) {
	var all []*Route
	cur := t
	for len(all) < max*3 {
		r := n.Earliest(from, to, cur)
		if r == nil {
			break
		}
		if len(all) > 0 && r.Arr.Equal(all[len(all)-1].Arr) && r.LeaveAt.Equal(all[len(all)-1].LeaveAt) {
			break
		}
		all = append(all, r)
		cur = r.LeaveAt.Add(time.Second)
	}
	for i, r := range all {
		beaten := false
		for _, later := range all[i+1:] {
			if !later.Arr.After(r.Arr) {
				beaten = true
				break
			}
		}
		if beaten {
			dominated++
			continue
		}
		routes = append(routes, r)
		if len(routes) == max {
			break
		}
	}
	if len(routes) > 0 {
		dominated += n.earlierDirect(from, to, t, routes[0].LeaveAt)
	}
	return routes, dominated
}

// earlierDirect counts journeys leaving from in [t, before) that also reach to: trains you could take
// earlier but that don't get you there sooner (the earliest-arrival search skips them).
func (n *Network) earlierDirect(from, to string, t, before time.Time) int {
	leaving := map[string]bool{}
	for i := range n.Conns {
		c := &n.Conns[i]
		if c.From == from && !c.Dep.Before(t) && c.Dep.Before(before) && (n.Exclude == nil || !n.Exclude(c)) {
			leaving[c.Journey] = true
		}
	}
	count := 0
	for j := range leaving {
		for i := range n.Conns {
			if n.Conns[i].Journey == j && n.Conns[i].To == to {
				count++
				break
			}
		}
	}
	return count
}

func minutes(d time.Duration) int { return int(d.Round(time.Minute) / time.Minute) }
