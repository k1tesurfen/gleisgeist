package stations

import (
	"context"
	"errors"
	"testing"

	"github.com/k1tesurfen/gleisgeist/internal/config"
	"github.com/k1tesurfen/gleisgeist/internal/source/dbstada"
)

type fakeLookup map[int]*dbstada.Station

func (f fakeLookup) StationByEVA(_ context.Context, eva int) (*dbstada.Station, error) {
	if s, ok := f[eva]; ok {
		return s, nil
	}
	return nil, errors.New("not found")
}

func TestResolve(t *testing.T) {
	lookup := fakeLookup{8004488: {Number: 4612, Name: "Nürtingen", IFOPT: "de:08116:2931", EVA: 8004488, RIL100: "TNU", Lat: 48.6, Lon: 9.3}}
	scope := []config.ScopeStation{
		{Key: "nuertingen", EVA: 8004488, Tiers: []string{config.TierCorridor}},
		{Key: "dobelstrasse", Name: "Dobelstraße", IFOPT: "de:08111:159", Tiers: []string{config.TierLastMile}},
	}
	rows, err := Resolve(context.Background(), scope, lookup)
	if err != nil {
		t.Fatal(err)
	}
	n := rows[0]
	if n.Name != "Nürtingen" || *n.StaDa != 4612 || *n.IFOPT != "de:08116:2931" || *n.RIL100 != "TNU" || *n.Lat != 48.6 {
		t.Errorf("DB station not enriched: %+v", n)
	}
	d := rows[1]
	if d.Name != "Dobelstraße" || d.EVA != nil || *d.IFOPT != "de:08111:159" || d.Lat != nil {
		t.Errorf("Stadtbahn stop wrong: %+v", d)
	}

	if _, err := Resolve(context.Background(), []config.ScopeStation{{Key: "x", EVA: 1, Tiers: []string{config.TierFullRun}}}, lookup); err == nil {
		t.Error("expected lookup error")
	}
}
