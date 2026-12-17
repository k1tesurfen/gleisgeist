package walks

import (
	"testing"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/router"
)

func d(s string) config.Duration {
	v, _ := time.ParseDuration(s)
	return config.Duration(v)
}

var net = config.Network{
	Transfers: []config.TransferRule{
		{ID: "default", Normal: d("2m"), Run: d("1m")},
		{ID: "same-platform", SamePlatform: true, Normal: d("1m")},
		{ID: "cannstatt", Station: "bad-cannstatt", Normal: d("3m"), Run: d("90s")},
		{ID: "cannstatt-cross", Station: "bad-cannstatt", Platforms: [][]string{{"1", "2", "3"}, {"4", "5"}}, Normal: d("4m"), Run: d("2m")},
	},
	Footpaths: []config.Footpath{{ID: "klett-hbf", From: "klett", To: "hbf", Normal: d("7m"), Run: d("4m")}},
}

func TestTransferSpecificity(t *testing.T) {
	s := NewSet(net, nil)
	cases := []struct {
		pace         router.Pace
		st, arr, dep string
		want         time.Duration
	}{
		{router.Normal, "esslingen", "1", "2", 2 * time.Minute},
		{router.Run, "esslingen", "", "", time.Minute},
		{router.Normal, "esslingen", "3", "3", time.Minute},
		{router.Run, "esslingen", "3", "3", 30 * time.Second}, // run defaults to half
		{router.Normal, "bad-cannstatt", "1", "2", 3 * time.Minute},
		{router.Normal, "bad-cannstatt", "1", "5", 4 * time.Minute},
		{router.Run, "bad-cannstatt", "5 E-G", "2", 2 * time.Minute}, // either way round, platform suffix ignored
		{router.Normal, "bad-cannstatt", "", "5", 3 * time.Minute},
		{router.Normal, "klett", "Gleis 3", "Gleis 4", 2 * time.Minute}, // VVS platform names
		{router.Normal, "klett", "Gleis 3", "Gleis 3", time.Minute},
	}
	for _, c := range cases {
		if got := s.Transfer(c.pace, c.st, c.arr, c.dep); got != c.want {
			t.Errorf("%v %s %s->%s = %v, want %v", c.pace, c.st, c.arr, c.dep, got, c.want)
		}
	}
}

func TestMeasurementsReplaceEstimates(t *testing.T) {
	normal, run := 380, 500 // a slow run gets capped at the walking time
	s := NewSet(net, map[string]Measured{"klett-hbf": {NormalS: &normal, NormalCount: 2, RunS: &run, RunCount: 1}})
	links := s.Links()
	if len(links) != 1 || links[0].Duration != 380*time.Second || links[0].RunDuration != 380*time.Second {
		t.Fatalf("links %+v", links)
	}
	for _, it := range s.Items() {
		if it.ID == "klett-hbf" && (it.Estimate.NormalS != 420 || it.Effective.NormalS != 380) {
			t.Errorf("item %+v", it)
		}
	}
}

func TestMedian(t *testing.T) {
	if Median([]int{90, 30, 60}) != 60 || Median([]int{40, 30, 61, 90}) != 51 {
		t.Error("median")
	}
}
