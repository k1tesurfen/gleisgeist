package router

import "time"

// Verdicts for an option, relative to now.
const (
	VerdictMissed = "MISSED" // already gone
	VerdictRun    = "RUN"    // leave immediately, hurry
	VerdictGo     = "GO"     // leave now at normal pace
	VerdictFree   = "FREE"   // time to spare
	VerdictWait   = "WAIT"   // earlier departures exist but don't arrive earlier
)

// Option is a route with a verdict.
type Option struct {
	Route
	Verdict string `json:"verdict"`
	// SpareMin is the time until you have to leave (negative when missed).
	SpareMin int `json:"spare_min"`
	// Best marks the earliest arrival among the options.
	Best bool `json:"best"`
	// LeaveDoor is when to leave the door (home or office), or where you are: LeaveAt minus the walk to
	// the platform. DoorArr is the arrival at the door at the destination, when a door walk is known.
	LeaveDoor time.Time  `json:"leave_door"`
	DoorArr   *time.Time `json:"door_arr,omitempty"`
}

// Judge assigns verdicts. walk is the time from where you are to the platform of the first departure.
// dominated is the number of earlier departures that a later option matches on arrival.
func Judge(routes []*Route, now time.Time, walk time.Duration, dominated int) []Option {
	out := []Option{}
	bestArr := time.Time{}
	for _, r := range routes {
		if bestArr.IsZero() || r.Arr.Before(bestArr) {
			bestArr = r.Arr
		}
	}
	for i, r := range routes {
		spare := r.LeaveAt.Add(-walk).Sub(now)
		o := Option{Route: *r, SpareMin: int(spare.Truncate(time.Minute) / time.Minute), LeaveDoor: r.LeaveAt.Add(-walk)}
		switch {
		case spare < -time.Minute:
			o.Verdict = VerdictMissed
		case spare < 2*time.Minute:
			o.Verdict = VerdictRun
		case spare < 10*time.Minute:
			o.Verdict = VerdictGo
		default:
			o.Verdict = VerdictFree
		}
		if i == 0 && dominated > 0 && o.Verdict == VerdictFree {
			o.Verdict = VerdictWait
		}
		o.Best = r.Arr.Equal(bestArr)
		out = append(out, o)
	}
	return out
}
