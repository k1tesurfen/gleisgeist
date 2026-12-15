package vvsefa

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseDepartures(t *testing.T) {
	body, err := os.ReadFile("testdata/departures-klett.json")
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Europe/Berlin")
	b, err := ParseDepartures(body, time.Now(), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Events) != 6 {
		t.Fatalf("events = %d", len(b.Events))
	}
	e := b.Events[0]
	if e.Stop != "de:08111:6112" || e.TimeType != "ESTIMATED" || e.PlatformRT != "Gleis 3" {
		t.Errorf("event = %+v", e)
	}
	if d, ok := e.Delay(); !ok || d != 126*time.Second {
		t.Errorf("delay = %v", d)
	}
	j := b.Journeys[0]
	if j.Line != "U12" || j.Type != "STADTBAHN" || j.Operator != "SSB" || !strings.HasPrefix(j.ID, "vvs:20261216:") {
		t.Errorf("journey = %+v", j)
	}
	if len(b.Disruptions) == 0 || len(e.Disruptions) == 0 {
		t.Error("infos not parsed as disruptions")
	}
}

func TestParseDisruptions(t *testing.T) {
	body, err := os.ReadFile("testdata/addinfo.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseDisruptions(body, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Disruptions) != 3 {
		t.Fatalf("disruptions = %d", len(b.Disruptions))
	}
	d := b.Disruptions[0]
	if d.ID != "vvs:ems-21064" || d.Cause != "roadworks" || d.Provider != "SSB" || len(d.Lines) == 0 || d.ValidTo == nil {
		t.Errorf("disruption = %+v", d)
	}
}
