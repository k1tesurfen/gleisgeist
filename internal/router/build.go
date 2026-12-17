package router

import (
	"sort"
	"time"
)

// StopEvent is the router's view of a stop event (filled from analyze.Event by the caller).
type StopEvent struct {
	JourneyID string
	Station   string
	Kind      string // "A" or "D"
	Sched     time.Time
	RT        time.Time
	RealTime  bool
	Cancelled bool
	Platform  string
	Line      string
	Number    string
	Type      string
}

// BuildConns turns stop events into connections: per journey, consecutive stations ordered by planned
// time. Cancelled departures or arrivals break the connection between two stations.
func BuildConns(events []StopEvent) []Conn {
	byJourney := map[string][]StopEvent{}
	for _, e := range events {
		byJourney[e.JourneyID] = append(byJourney[e.JourneyID], e)
	}
	type stop struct {
		station  string
		arr, dep *StopEvent
		sched    time.Time
	}
	var conns []Conn
	for _, evs := range byJourney {
		// Group by station, in order of planned time.
		sort.SliceStable(evs, func(i, j int) bool {
			if !evs[i].Sched.Equal(evs[j].Sched) {
				return evs[i].Sched.Before(evs[j].Sched)
			}
			return evs[i].Kind < evs[j].Kind // A before D
		})
		var stops []*stop
		for i := range evs {
			e := &evs[i]
			var s *stop
			if len(stops) > 0 && stops[len(stops)-1].station == e.Station {
				s = stops[len(stops)-1]
			} else {
				s = &stop{station: e.Station, sched: e.Sched}
				stops = append(stops, s)
			}
			if e.Kind == "A" {
				s.arr = e
			} else {
				s.dep = e
			}
		}
		for i := 0; i+1 < len(stops); i++ {
			a, b := stops[i], stops[i+1]
			dep := a.dep
			if dep == nil {
				continue // no departure known (e.g. terminus or arrival-only data)
			}
			arr := b.arr
			if arr == nil {
				arr = b.dep // through stop known only by its departure (e.g. Stadtbahn)
			}
			if arr == nil || dep.Cancelled || arr.Cancelled || arr.RT.Before(dep.RT) {
				continue
			}
			conns = append(conns, Conn{
				Journey: dep.JourneyID, Line: dep.Line, Number: dep.Number, Type: dep.Type,
				From: a.station, To: b.station, Dep: dep.RT, Arr: arr.RT, DepSched: dep.Sched, ArrSched: arr.Sched,
				DepPlatform: dep.Platform, ArrPlatform: arr.Platform, RealTime: dep.RealTime || arr.RealTime,
			})
		}
	}
	return conns
}
