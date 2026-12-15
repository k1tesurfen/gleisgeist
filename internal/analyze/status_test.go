package analyze

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)

func ev(line string, delayMin int, cancelled bool) Event {
	tt := "PREVIEW"
	if delayMin < 0 {
		tt, delayMin = "SCHEDULE", 0
	}
	return Event{Line: line, Type: "REGIONAL_TRAIN", Sched: t0, RT: t0.Add(time.Duration(delayMin) * time.Minute),
		TimeType: tt, Cancelled: cancelled}
}

func TestSeverity(t *testing.T) {
	cases := map[int]Event{0: ev("x", 4, false), 1: ev("x", 5, false), 2: ev("x", 15, false), 3: ev("x", 30, false)}
	for want, e := range cases {
		if got := Severity(&e); got != want {
			t.Errorf("Severity(%v) = %d, want %d", e.RT.Sub(e.Sched), got, want)
		}
	}
	c := ev("x", 0, true)
	if Severity(&c) != 3 {
		t.Error("cancelled should be 3")
	}
	s := ev("x", -1, false)
	if Severity(&s) != 0 {
		t.Error("schedule-only should be 0")
	}
}

func TestComputeStress(t *testing.T) {
	var deps []Event
	for range 8 {
		deps = append(deps, ev("S1", 0, false))
	}
	s := ComputeStress(deps)
	if s.Level != LevelOK || s.Index != 0 || s.Total != 8 {
		t.Errorf("calm Hbf: %+v", s)
	}
	deps = append(deps, ev("MEX18", 20, false), ev("RE6", 0, true), ev("ICE", 35, false))
	s = ComputeStress(deps)
	// sum = 2 + 3 + 3 = 8 over 11 departures: 10*8/33 = 2.4
	if s.Level != LevelDegraded || s.Index != 2.4 || s.Cancelled != 1 || s.Delayed != 2 {
		t.Errorf("stressed Hbf: %+v", s)
	}
	if ComputeStress(deps[:3]).Level != LevelUnknown {
		t.Error("too few departures should be unknown")
	}
}

func leg(line string, delay int, cancelled bool) Leg {
	d := ev(line, delay, cancelled)
	return Leg{Dep: d, Arr: d}
}

func TestComputeCorridor(t *testing.T) {
	cases := []struct {
		name string
		legs []Leg
		want string
	}{
		{"empty", nil, LevelUnknown},
		{"calm", []Leg{leg("MEX18", 1, false), leg("RE6", 3, false)}, LevelOK},
		{"one late", []Leg{leg("MEX18", 12, false), leg("RE6", 0, false), leg("MEX12", 1, false)}, LevelDegraded},
		{"one cancelled", []Leg{leg("MEX18", 0, true), leg("RE6", 0, false)}, LevelDegraded},
		{"two cancelled", []Leg{leg("MEX18", 0, true), leg("RE6", 0, true), leg("MEX12", 0, false)}, LevelBroken},
		{"all very late", []Leg{leg("MEX18", 20, false), leg("RE6", 17, false), leg("MEX12", 16, false)}, LevelBroken},
	}
	for _, tc := range cases {
		if got := ComputeCorridor(tc.legs).Level; got != tc.want {
			t.Errorf("%s: level %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestComputeTramIgnoresOtherLines(t *testing.T) {
	deps := []Event{ev("U15", 0, true), ev("U15", 0, true), ev("U15", 0, true), ev("U5", 1, false)}
	if got := ComputeTram(deps, []string{"U5", "U6"}); got.Level != LevelOK || got.Total != 1 {
		t.Errorf("tram = %+v", got)
	}
}

func TestHeadline(t *testing.T) {
	c := ComputeCorridor([]Leg{leg("MEX18", 17, false), leg("RE6", 0, true), leg("MEX12", 2, false)})
	if h := Headline(c, 3, time.UTC); h != "RE6 07:00 cancelled, MEX18 07:00 +17" {
		t.Errorf("headline = %q", h)
	}
}
