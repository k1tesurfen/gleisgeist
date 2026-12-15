package dbboards

import (
	"os"
	"testing"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/model"
)

func TestParseDepartures(t *testing.T) {
	body, err := os.ReadFile("testdata/departures-nuertingen.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse(body, Departures, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Events) != 3 || len(b.Journeys) != 3 {
		t.Fatalf("events=%d journeys=%d", len(b.Events), len(b.Journeys))
	}

	var re6 *model.StopEvent
	for i := range b.Events {
		if b.Events[i].JourneyID != "" && b.Events[i].Kind != model.Departure {
			t.Errorf("kind = %c", b.Events[i].Kind)
		}
		for _, c := range b.Events[i].CauseCodes {
			if c == 36 {
				re6 = &b.Events[i]
			}
		}
	}
	if re6 == nil {
		t.Fatal("no event with cause code 36")
	}
	if d, ok := re6.Delay(); !ok || d != 32*time.Minute {
		t.Errorf("RE6 delay = %v %v, want 32m", d, ok)
	}
	if re6.Stop != "8004488" || re6.PlatformRT != "1" || re6.TimeType != "PREVIEW" {
		t.Errorf("RE6 event = %+v", re6)
	}

	var mex *model.Journey
	for i := range b.Journeys {
		if b.Journeys[i].Number == "19381" {
			mex = &b.Journeys[i]
		}
	}
	if mex == nil || mex.Line != "MEX18" || mex.Origin != "8000157" || mex.Destination != "8000141" ||
		mex.Operator != "Arverio Baden-Württemberg" || mex.ServiceDate.Format("2006-01-02") != "2026-12-15" {
		t.Errorf("MEX18 journey = %+v", mex)
	}
	if len(b.Causes) != 1 || b.Causes[0].Text != "Technische Störung am Zug" {
		t.Errorf("causes = %+v", b.Causes)
	}
	if len(b.Disruptions) != 1 || b.Disruptions[0].ID[:3] != "db:" {
		t.Errorf("disruptions = %+v", b.Disruptions)
	}
}

func TestExtraFieldsAndCancellation(t *testing.T) {
	body := []byte(`{"departures":[{"evaNumber":"1","journeyId":"20261216-x","time":"2026-12-16T07:00:00+01:00",
		"timeSchedule":"2026-12-16T07:00:00+01:00","timeType":"SCHEDULE","canceled":true,"pastDisruptions":true,
		"transport":{"type":"REGIONAL_TRAIN","journeyNumber":1,"line":{"name":"RE6"}}}]}`)
	b, err := Parse(body, Departures, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e := b.Events[0]
	if !e.Cancelled || e.Extra["pastDisruptions"] != true {
		t.Errorf("event = %+v", e)
	}
}

func TestNewRequestWindow(t *testing.T) {
	start := time.Date(2026, 12, 16, 7, 0, 0, 0, time.FixedZone("CET", 3600))
	r := NewRequest(8004488, start)
	if r.StopPlaceOrStation.EvaNumbers[0] != "8004488" || r.TimeWindow.TimeStart != "2026-12-16T07:00:00+01:00" {
		t.Errorf("request = %+v", r)
	}
}
