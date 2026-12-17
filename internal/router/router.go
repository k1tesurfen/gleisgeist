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
	ArrPlatform string
	RealTime    bool
}

// Pace is how fast you move on foot: it selects walking and transfer times.
type Pace int

const (
	Normal Pace = iota
	Run
)

func (p Pace) String() string {
	if p == Run {
		return "run"
	}
	return "normal"
}

// TransferFunc returns the minimum time between arriving at arrPlatform and departing from depPlatform
// at a station. Platforms may be empty when unknown.
type TransferFunc func(p Pace, station, arrPlatform, depPlatform string) time.Duration

// StationTransfers is a TransferFunc with one time per station and a default, the same for both paces.
func StationTransfers(perStation map[string]time.Duration, def time.Duration) TransferFunc {
	return func(_ Pace, st, _, _ string) time.Duration {
		if d, ok := perStation[st]; ok {
			return d
		}
		return def
	}
}

// Link is a walk or an estimated frequent service between two stations.
type Link struct {
	From, To string
	Duration time.Duration
	// RunDuration is the time when running (walks only). Zero means the same as Duration.
	RunDuration time.Duration
	// Estimate marks a frequent service (e.g. the Stadtbahn beyond the real-time horizon) rather than a
	// walk. Duration then includes a full headway of waiting.
	Estimate bool
	Label    string
}

// Network is the input of a query.
type Network struct {
	Conns    []Conn // sorted by Dep
	Links    map[string][]Link
	Transfer TransferFunc
	// Pace selects walking and transfer times for the search. Routes found at Run pace mark the legs
	// that would not work at Normal pace.
	Pace Pace
	// Exclude lines (e.g. buses) from routing.
	Exclude func(c *Conn) bool
}

// NewNetwork sorts connections and indexes links (both directions).
func NewNetwork(conns []Conn, links []Link, transfer TransferFunc) *Network {
	sort.SliceStable(conns, func(i, j int) bool { return conns[i].Dep.Before(conns[j].Dep) })
	n := &Network{Conns: conns, Links: map[string][]Link{}, Transfer: transfer}
	for _, l := range links {
		n.Links[l.From] = append(n.Links[l.From], l)
		back := l
		back.From, back.To = l.To, l.From
		n.Links[l.To] = append(n.Links[l.To], back)
	}
	return n
}

func (n *Network) transfer(p Pace, st, arrPlatform, depPlatform string) time.Duration {
	if n.Transfer == nil {
		return 2 * time.Minute
	}
	return n.Transfer(p, st, arrPlatform, depPlatform)
}

func (l *Link) duration(p Pace) time.Duration {
	if p == Run && l.RunDuration > 0 && !l.Estimate {
		return l.RunDuration
	}
	return l.Duration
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
	ArrPlatform string    `json:"arr_platform,omitempty"`
	RealTime    bool      `json:"realtime"`
	Label       string    `json:"label,omitempty"`
	// SlackMin is the spare time before this leg after the minimum transfer time (rides after a transfer).
	SlackMin *int `json:"transfer_slack_min,omitempty"`
	// Run marks a leg that only works when running: a walk at running pace, or a ride whose transfer
	// is shorter than the normal minimum transfer time.
	Run bool `json:"run,omitempty"`

	normalWalk time.Duration // walks: the time at normal pace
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
	// Pace is "run" when some leg only works when running, else "normal".
	Pace string `json:"pace"`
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
				arrPl := ""
				if l.conn >= 0 {
					arrPl = n.Conns[l.conn].ArrPlatform
				}
				ready = ready.Add(n.transfer(n.Pace, c.From, arrPl, c.DepPlatform))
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
	return n.reconstruct(labels, from, to, t)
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
		arr := at.Add(lk.duration(n.Pace))
		if lk.Estimate {
			arr = arr.Add(n.transfer(n.Pace, st, "", ""))
		}
		if l, ok := labels[lk.To]; !ok || arr.Before(l.arr) {
			labels[lk.To] = &label{arr: arr, byVehicle: lk.Estimate, conn: -1, link: lk, linkFrom: st}
			n.relaxLinksDepth(labels, lk.To, arr, depth+1)
		}
	}
}

func (n *Network) reconstruct(labels map[string]*label, from, to string, start time.Time) *Route {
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
			d := l.link.duration(n.Pace)
			legs = append(legs, Leg{Kind: kind, From: l.linkFrom, To: st, Dep: l.arr.Add(-d), Arr: l.arr, Label: l.link.Label,
				normalWalk: l.link.Duration})
			st = l.linkFrom
		case l.conn >= 0:
			b, a := &n.Conns[l.board], &n.Conns[l.conn]
			legs = append(legs, Leg{
				Kind: "ride", Journey: a.Journey, Line: a.Line, Number: a.Number, Type: a.Type,
				From: b.From, To: a.To, Dep: b.Dep, Arr: a.Arr, DepSched: b.DepSched, ArrSched: a.ArrSched,
				DepDelayMin: minutes(b.Dep.Sub(b.DepSched)), ArrDelayMin: minutes(a.Arr.Sub(a.ArrSched)),
				Platform: b.DepPlatform, ArrPlatform: a.ArrPlatform, RealTime: b.RealTime || a.RealTime,
			})
			st = b.From
		default:
			return nil
		}
	}
	slices.Reverse(legs)
	return finish(legs, n, start)
}

// finish computes the route summary. Walks before the first ride are scheduled to end at its departure;
// at Run pace they are walked at normal pace when that still leaves after start.
func finish(legs []Leg, n *Network, start time.Time) *Route {
	r := &Route{Legs: legs, Pace: Normal.String()}
	first := -1
	for i, l := range legs {
		if l.Kind == "ride" {
			first = i
			break
		}
	}
	if first > 0 {
		schedule := func(normal bool) {
			end := legs[first].Dep
			for i := first - 1; i >= 0; i-- {
				d := legs[i].Arr.Sub(legs[i].Dep)
				if normal && legs[i].Kind == "walk" {
					d = legs[i].normalWalk
				}
				legs[i].Arr, legs[i].Dep = end, end.Add(-d)
				end = legs[i].Dep
			}
		}
		schedule(false)
		if n.Pace == Run {
			saved := slices.Clone(legs[:first])
			schedule(true)
			if legs[0].Dep.Before(start) {
				// Too late at normal pace: these walks need running.
				copy(legs, saved)
				for i := range first {
					if legs[i].Kind == "walk" && legs[i].Arr.Sub(legs[i].Dep) < legs[i].normalWalk {
						legs[i].Run = true
					}
				}
			}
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
	var prevStation, prevPlatform string
	afterWalk := false
	rides := 0
	for i := range legs {
		l := &legs[i]
		switch l.Kind {
		case "estimate":
			r.Estimate = true
		case "walk":
			// A walk between rides at Run pace: does the next ride still work at normal pace?
			if i > first && first >= 0 && n.Pace == Run && i+1 < len(legs) && legs[i+1].Kind == "ride" &&
				l.Dep.Add(l.normalWalk).After(legs[i+1].Dep) {
				l.Run = true
			}
		case "ride":
			rides++
			if !prevArr.IsZero() {
				gap := l.Dep.Sub(prevArr)
				var slack int
				if afterWalk {
					slack = minutes(gap) // no transfer time after a walk
				} else {
					slack = minutes(gap - n.transfer(n.Pace, prevStation, prevPlatform, l.Platform))
					if n.Pace == Run && gap < n.transfer(Normal, prevStation, prevPlatform, l.Platform) {
						l.Run = true
					}
				}
				l.SlackMin = &slack
				if r.MinSlack == nil || slack < *r.MinSlack {
					r.MinSlack = &slack
				}
			}
		}
		switch {
		case l.Kind == "ride" || l.Kind == "estimate":
			prevArr, prevStation, prevPlatform, afterWalk = l.Arr, l.To, l.ArrPlatform, false
		case !prevArr.IsZero():
			prevArr, afterWalk = l.Arr, true
		}
		if l.Run {
			r.Pace = Run.String()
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
