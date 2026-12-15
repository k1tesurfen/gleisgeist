// Package model holds the normalized records that parsers produce and the store persists.
package model

import "time"

// Kinds of stop events.
const (
	Arrival   = 'A'
	Departure = 'D'
)

// Time types. DB uses its own values (SCHEDULE, PREVIEW, ...); VVS events are mapped to these.
const (
	TimeSchedule  = "SCHEDULE"
	TimeEstimated = "ESTIMATED"
)

// Journey is one run of a vehicle on one service day.
type Journey struct {
	ID          string
	Source      string
	ServiceDate time.Time // date only, UTC midnight
	Type        string
	Category    string
	Line        string
	Number      string
	Operator    string
	Origin      string
	Destination string
	TravelsWith []string
}

// StopEvent is the state of one arrival or departure as seen in one response.
type StopEvent struct {
	JourneyID     string
	Stop          string
	Kind          byte
	Sched         time.Time
	RT            time.Time
	TimeType      string
	PlatformSched string
	PlatformRT    string
	Cancelled     bool
	CauseCodes    []int32
	Disruptions   []string
	Extra         map[string]any
}

// Key identifies a stop event.
type Key struct {
	JourneyID string
	Stop      string
	Kind      byte
}

func (e *StopEvent) Key() Key { return Key{e.JourneyID, e.Stop, e.Kind} }

// Delay is RT - Sched, and false when there is no real-time data.
func (e *StopEvent) Delay() (time.Duration, bool) {
	if e.TimeType == TimeSchedule {
		return 0, false
	}
	return e.RT.Sub(e.Sched), true
}

// CauseCode is a DB RIS cause code with its text.
type CauseCode struct {
	Code int32
	Text string
}

// Disruption is a disruption or information message.
type Disruption struct {
	ID        string
	Source    string
	Cause     string
	Effect    string
	Priority  string
	Title     string
	Text      string
	Lines     []string
	Provider  string
	ValidFrom *time.Time
	ValidTo   *time.Time
}

// Batch is everything parsed from one response.
type Batch struct {
	SeenAt      time.Time
	Journeys    []Journey
	Events      []StopEvent
	Causes      []CauseCode
	Disruptions []Disruption
}
