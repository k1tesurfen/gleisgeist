package router

import (
	"testing"
	"time"
)

var base = time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)

func at(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }

func ride(j, line, from string, dep int, to string, arr int) []StopEvent {
	return []StopEvent{
		{JourneyID: j, Station: from, Kind: "D", Sched: at(dep), RT: at(dep), RealTime: true, Line: line},
		{JourneyID: j, Station: to, Kind: "A", Sched: at(arr), RT: at(arr), RealTime: true, Line: line},
	}
}

// The catch-up scenario from docs/REALTIME.md: the delayed MEX just left Hbf, the S1 overtakes it to
// Esslingen, where it can still be caught.
func TestCatchUpViaS1(t *testing.T) {
	var evs []StopEvent
	mex := ride("mex12", "MEX12", "hbf", 10, "esslingen", 30) // delayed, crawling
	mex = append(mex, ride("mex12", "MEX12", "esslingen", 31, "nuertingen", 55)...)
	evs = append(evs, mex...)
	evs = append(evs, ride("s1", "S1", "hbf", 14, "esslingen", 26)...)
	evs = append(evs, ride("re6", "RE6", "hbf", 41, "nuertingen", 69)...)

	n := NewNetwork(BuildConns(evs), nil, StationTransfers(nil, 2*time.Minute))
	r := n.Earliest("hbf", "nuertingen", at(12))
	if r == nil {
		t.Fatal("no route")
	}
	if !r.Arr.Equal(at(55)) || r.Transfers != 1 || r.Legs[0].Line != "S1" || r.Legs[1].Line != "MEX12" {
		t.Fatalf("expected S1 + MEX12 arriving 17:55, got %+v", r)
	}
	if r.MinSlack == nil || *r.MinSlack != 3 {
		t.Errorf("transfer slack = %v, want 3 (17:26 + 2 min transfer -> 17:31)", r.MinSlack)
	}

	// With a 6-minute minimum transfer at Esslingen the catch-up fails and the RE6 wins.
	n.Transfer = StationTransfers(map[string]time.Duration{"esslingen": 6 * time.Minute}, 2*time.Minute)
	r = n.Earliest("hbf", "nuertingen", at(12))
	if r == nil || r.Legs[0].Line != "RE6" || !r.Arr.Equal(at(69)) {
		t.Fatalf("expected RE6, got %+v", r)
	}
}

func TestCancelledConnectionsAreSkipped(t *testing.T) {
	evs := ride("a", "MEX18", "hbf", 5, "nuertingen", 30)
	evs[0].Cancelled = true
	evs = append(evs, ride("b", "RE6", "hbf", 20, "nuertingen", 48)...)
	n := NewNetwork(BuildConns(evs), nil, StationTransfers(nil, 2*time.Minute))
	r := n.Earliest("hbf", "nuertingen", at(0))
	if r == nil || r.Legs[0].Line != "RE6" {
		t.Fatalf("got %+v", r)
	}
}

func TestFootpathAndEstimatedTram(t *testing.T) {
	evs := ride("t", "RE6", "nuertingen", 0, "hbf", 30)
	links := []Link{
		{From: "hbf", To: "klett", Duration: 7 * time.Minute, Label: "walk"},
		{From: "klett", To: "dobel", Duration: 11 * time.Minute, Estimate: true, Label: "Stadtbahn"},
	}
	n := NewNetwork(BuildConns(evs), links, StationTransfers(map[string]time.Duration{"klett": 2 * time.Minute}, 2*time.Minute))
	r := n.Earliest("nuertingen", "dobel", at(-5))
	if r == nil || len(r.Legs) != 3 || r.Legs[1].Kind != "walk" || r.Legs[2].Kind != "estimate" || !r.Estimate {
		t.Fatalf("got %+v", r)
	}
	// 17:30 arrival + 7 walk = 17:37, + 2 transfer + 11 estimate = 17:50
	if !r.Arr.Equal(at(50)) {
		t.Errorf("arrival %v", r.Arr)
	}
}

func TestOptionsDropDominatedAndJudge(t *testing.T) {
	var evs []StopEvent
	evs = append(evs, ride("early", "MEX18", "hbf", 5, "nuertingen", 50)...) // slow, delayed
	evs = append(evs, ride("later", "RE6", "hbf", 15, "nuertingen", 45)...)  // overtakes
	evs = append(evs, ride("last", "MEX12", "hbf", 35, "nuertingen", 65)...)
	n := NewNetwork(BuildConns(evs), nil, StationTransfers(nil, 2*time.Minute))
	routes, dominated := n.Options("hbf", "nuertingen", at(0), 3)
	if dominated != 1 || len(routes) != 2 || routes[0].Legs[0].Line != "RE6" {
		t.Fatalf("routes=%d dominated=%d first=%+v", len(routes), dominated, routes[0])
	}
	opts := Judge(routes, at(0), 0, dominated)
	if opts[0].Verdict != VerdictWait || !opts[0].Best || opts[1].Verdict != VerdictFree {
		t.Errorf("verdicts %s %s", opts[0].Verdict, opts[1].Verdict)
	}
	opts = Judge(routes, at(14), 0, 0)
	if opts[0].Verdict != VerdictRun {
		t.Errorf("1 minute before departure: %s", opts[0].Verdict)
	}
}

func platformRide(j, line, from string, dep int, depPl, to string, arr int, arrPl string) []StopEvent {
	evs := ride(j, line, from, dep, to, arr)
	evs[0].Platform, evs[1].Platform = depPl, arrPl
	return evs
}

// Transfer times depend on the platforms: same platform is quick, the other side of the station slow.
func TestPlatformTransfer(t *testing.T) {
	evs := platformRide("s", "S1", "hbf", 0, "101", "cannstatt", 4, "1")
	evs = append(evs, platformRide("mex", "MEX18", "cannstatt", 7, "5", "nuertingen", 30, "1")...)
	evs = append(evs, platformRide("re", "RE6", "cannstatt", 20, "4", "nuertingen", 45, "2")...)
	tf := func(p Pace, st, arr, dep string) time.Duration {
		if arr == "1" && dep == "5" {
			if p == Run {
				return 2 * time.Minute
			}
			return 4 * time.Minute
		}
		return 2 * time.Minute
	}
	n := NewNetwork(BuildConns(evs), nil, tf)
	r := n.Earliest("hbf", "nuertingen", at(0))
	if r == nil || r.Legs[1].Line != "RE6" || r.Pace != "normal" {
		t.Fatalf("normal pace: want S1 + RE6, got %+v", r)
	}
	n.Pace = Run
	r = n.Earliest("hbf", "nuertingen", at(0))
	if r == nil || r.Legs[1].Line != "MEX18" || r.Pace != "run" || !r.Legs[1].Run || r.Legs[0].Run {
		t.Fatalf("run pace: want S1 + MEX18 with a run transfer, got %+v", r)
	}
	if r.Legs[1].SlackMin == nil || *r.Legs[1].SlackMin != 1 {
		t.Errorf("slack at running pace = %v, want 1", r.Legs[1].SlackMin)
	}
}

// The Stadtbahn to Klett, a short walk to the S-Bahn and the S-Bahn to Bad Cannstatt beat the long
// walk to the main station tracks; the walk only works when running.
func TestRunningWalk(t *testing.T) {
	evs := ride("u", "U14", "dobel", 0, "klett", 6)
	evs = append(evs, ride("s", "S2", "tief", 8, "cannstatt", 12)...)
	evs = append(evs, ride("mex", "MEX18", "cannstatt", 16, "nuertingen", 40)...)
	evs = append(evs, ride("mex", "MEX18", "hbf", 9, "cannstatt", 15)...) // gone before you get there
	evs = append(evs, ride("re", "RE6", "hbf", 30, "nuertingen", 58)...)
	links := []Link{
		{From: "klett", To: "tief", Duration: 3 * time.Minute, RunDuration: 90 * time.Second, Label: "walk"},
		{From: "klett", To: "hbf", Duration: 7 * time.Minute, RunDuration: 4 * time.Minute, Label: "walk"},
	}
	n := NewNetwork(BuildConns(evs), links, StationTransfers(nil, 2*time.Minute))
	r := n.Earliest("dobel", "nuertingen", at(-1))
	if r == nil || !r.Arr.Equal(at(58)) {
		t.Fatalf("normal pace: want RE6 at 58, got %+v", r)
	}
	n.Pace = Run
	r = n.Earliest("dobel", "nuertingen", at(-1))
	if r == nil || !r.Arr.Equal(at(40)) || r.Pace != "run" {
		t.Fatalf("run pace: want arrival 40 via S2 and MEX18, got %+v", r)
	}
	var walk *Leg
	for i := range r.Legs {
		if r.Legs[i].Kind == "walk" {
			walk = &r.Legs[i]
		}
	}
	if walk == nil || walk.To != "tief" || !walk.Run {
		t.Errorf("want a running walk to the S-Bahn, got %+v", r.Legs)
	}
}
