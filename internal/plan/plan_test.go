package plan

import (
	"testing"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/router"
)

func TestMergeRunOnly(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 16, 17, m, 0, 0, time.UTC) }
	normal := []*router.Route{
		{LeaveAt: at(0), Arr: at(58), Pace: "normal"},
		{LeaveAt: at(20), Arr: at(70), Pace: "normal"},
	}
	fast := []*router.Route{
		{LeaveAt: at(0), Arr: at(40), Pace: "run"},    // only by running, arrives much earlier: keep
		{LeaveAt: at(0), Arr: at(58), Pace: "normal"}, // same as a normal one: skip
		{LeaveAt: at(15), Arr: at(75), Pace: "run"},   // a later normal route is faster: skip
	}
	got := MergeRunOnly(normal, fast, 2)
	if len(got) != 3 || got[1].Arr != at(40) {
		t.Fatalf("got %d routes: %+v", len(got), got)
	}
}
