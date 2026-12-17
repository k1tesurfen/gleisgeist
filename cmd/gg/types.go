package main

import "time"

// Client-side copies of the API types (only the fields gg uses), so gg does not depend on server code.

type pulse struct {
	Level     string    `json:"level"`
	Version   int64     `json:"version"`
	Alert     bool      `json:"alert"`
	Direction string    `json:"direction"`
	Headline  string    `json:"headline"`
	HbfStress float64   `json:"hbf_stress"`
	UpdatedAt time.Time `json:"updated_at"`
}

type event struct {
	JourneyID  string    `json:"journey_id"`
	Kind       string    `json:"kind"`
	Station    string    `json:"station"`
	Sched      time.Time `json:"sched"`
	RT         time.Time `json:"rt"`
	TimeType   string    `json:"time_type"`
	Platform   string    `json:"platform"`
	Cancelled  bool      `json:"cancelled"`
	CauseCodes []int     `json:"cause_codes"`
	Type       string    `json:"type"`
	Line       string    `json:"line"`
	Number     string    `json:"number"`
	Operator   string    `json:"operator"`
	Dest       string    `json:"destination"`
}

func (e event) delayMin() (int, bool) {
	if e.TimeType == "SCHEDULE" {
		return 0, false
	}
	return int(e.RT.Sub(e.Sched).Round(time.Minute) / time.Minute), true
}

type leg struct {
	Dep event `json:"dep"`
	Arr event `json:"arr"`
}

type corridor struct {
	Level     string `json:"level"`
	Trains    int    `json:"trains"`
	Delayed   int    `json:"delayed"`
	Cancelled int    `json:"cancelled"`
	MedianMin int    `json:"median_delay_min"`
	MaxMin    int    `json:"max_delay_min"`
	Legs      []leg  `json:"legs"`
}

type situation struct {
	At        time.Time `json:"at"`
	Level     string    `json:"level"`
	Direction string    `json:"direction"`
	Alert     bool      `json:"alert"`
	Headline  string    `json:"headline"`
	Hbf       struct {
		Level     string  `json:"level"`
		Index     float64 `json:"index"`
		Total     int     `json:"departures"`
		Delayed   int     `json:"delayed"`
		Cancelled int     `json:"cancelled"`
	} `json:"hbf"`
	ToWork corridor `json:"corridor_to_work"`
	ToHome corridor `json:"corridor_to_home"`
	Tram   struct {
		Level     string   `json:"level"`
		Lines     []string `json:"lines"`
		Total     int      `json:"departures"`
		Delayed   int      `json:"delayed"`
		Cancelled int      `json:"cancelled"`
		MedianMin int      `json:"median_delay_min"`
	} `json:"stadtbahn"`
	Disruptions []struct {
		Source string   `json:"source"`
		Cause  string   `json:"cause"`
		Title  string   `json:"title"`
		Lines  []string `json:"lines"`
	} `json:"disruptions"`
}

type routeLeg struct {
	Kind        string    `json:"kind"`
	Journey     string    `json:"journey"`
	Line        string    `json:"line"`
	Number      string    `json:"number"`
	From        string    `json:"from"`
	To          string    `json:"to"`
	Dep         time.Time `json:"dep"`
	Arr         time.Time `json:"arr"`
	DepDelayMin int       `json:"dep_delay_min"`
	ArrDelayMin int       `json:"arr_delay_min"`
	Platform    string    `json:"platform"`
	RealTime    bool      `json:"realtime"`
	Label       string    `json:"label"`
	SlackMin    *int      `json:"transfer_slack_min"`
	Run         bool      `json:"run"`
}

type option struct {
	Legs      []routeLeg `json:"legs"`
	LeaveAt   time.Time  `json:"leave_at"`
	Dep       time.Time  `json:"dep"`
	Arr       time.Time  `json:"arr"`
	Transfers int        `json:"transfers"`
	Tight     bool       `json:"tight"`
	Estimate  bool       `json:"estimate"`
	Verdict   string     `json:"verdict"`
	SpareMin  int        `json:"spare_min"`
	Best      bool       `json:"best"`
	Pace      string     `json:"pace"`
	LeaveDoor time.Time  `json:"leave_door"`
	DoorArr   *time.Time `json:"door_arr"`
}

type plan struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	At        time.Time `json:"at"`
	WalkMin   int       `json:"walk_to_platform_min"`
	WalkS     int       `json:"walk_to_platform_s"`
	DoorFrom  string    `json:"door_from"`
	WalkAfter int       `json:"walk_from_platform_s"`
	DoorTo    string    `json:"door_to"`
	Options   []option  `json:"options"`
	Dominated int       `json:"earlier_departures_not_faster"`
	Conns     int       `json:"network_connections"`
}
