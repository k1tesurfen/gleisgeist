package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadRepositoryConfig(t *testing.T) {
	t.Setenv(EnvDatabaseURL, "postgres://example")
	t.Setenv(EnvDBClientID, "id")
	t.Setenv(EnvDBAPIKey, "key")

	c, err := Load("../../config/gleisgeist.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Timeout.D() != 20*time.Second {
		t.Errorf("timeout = %v", c.HTTP.Timeout.D())
	}
	if c.Location.String() != "Europe/Berlin" {
		t.Errorf("location = %v", c.Location)
	}
	if !strings.HasSuffix(c.StationsFile, filepath.Join("config", "stations.yaml")) {
		t.Errorf("stations file not resolved relative to config: %s", c.StationsFile)
	}
	if err := c.RequireDatabase(); err != nil {
		t.Error(err)
	}
	if err := c.RequireDBCredentials(); err != nil {
		t.Error(err)
	}

	scope, err := LoadScope(c.StationsFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(scope) < 20 {
		t.Errorf("scope has only %d stations", len(scope))
	}
}

func TestLoadRejectsUnknownFields(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte("timezone: Europe/Berlin\nbogus: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("expected error for unknown field")
	}
}

func TestMissingSecrets(t *testing.T) {
	t.Setenv(EnvDatabaseURL, "")
	t.Setenv(EnvDBClientID, "")
	t.Setenv(EnvDBAPIKey, "")
	c, err := Load("../../config/gleisgeist.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.RequireDatabase() == nil {
		t.Error("expected missing database URL error")
	}
	if err := c.RequireDBCredentials(); err == nil || !strings.Contains(err.Error(), EnvDBAPIKey) {
		t.Errorf("expected missing credentials error, got %v", err)
	}
}

func TestValidateScope(t *testing.T) {
	ok := ScopeStation{Key: "nuertingen", EVA: 8004488, Tiers: []string{TierCorridor}}
	cases := map[string][]ScopeStation{
		"bad key":       {{Key: "Nürtingen", EVA: 1, Tiers: []string{TierCorridor}}},
		"duplicate key": {ok, {Key: "nuertingen", EVA: 2, Tiers: []string{TierCorridor}}},
		"duplicate eva": {ok, {Key: "other", EVA: 8004488, Tiers: []string{TierCorridor}}},
		"no ids":        {{Key: "x", Name: "X", Tiers: []string{TierCorridor}}},
		"no name":       {{Key: "x", IFOPT: "de:1", Tiers: []string{TierCorridor}}},
		"unknown tier":  {{Key: "x", EVA: 1, Tiers: []string{"nope"}}},
		"no tiers":      {{Key: "x", EVA: 1}},
		"empty":         {},
	}
	for name, sc := range cases {
		if err := ValidateScope(sc); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if err := ValidateScope([]ScopeStation{ok, {Key: "dobelstrasse", Name: "Dobelstraße", IFOPT: "de:08111:159", Tiers: []string{TierLastMile}}}); err != nil {
		t.Errorf("valid scope rejected: %v", err)
	}
}

func TestHighWindows(t *testing.T) {
	c, err := Load("../../config/gleisgeist.yaml")
	if err != nil {
		t.Fatal(err)
	}
	loc := c.Location
	cases := []struct {
		t    time.Time
		high bool
	}{
		{time.Date(2026, 12, 16, 5, 29, 0, 0, loc), false}, // Wednesday
		{time.Date(2026, 12, 16, 5, 30, 0, 0, loc), true},
		{time.Date(2026, 12, 16, 10, 30, 0, 0, loc), false},
		{time.Date(2026, 12, 16, 17, 0, 0, 0, loc), true},
		{time.Date(2026, 12, 19, 7, 0, 0, 0, loc), false}, // Saturday
	}
	for _, tc := range cases {
		if got := c.Collector.IsHigh(tc.t); got != tc.high {
			t.Errorf("IsHigh(%v) = %v", tc.t, got)
		}
	}
	for _, tc := range []struct {
		t     time.Time
		quiet bool
	}{
		{time.Date(2026, 12, 16, 0, 59, 0, 0, loc), false},
		{time.Date(2026, 12, 16, 1, 0, 0, 0, loc), true},
		{time.Date(2026, 12, 19, 3, 59, 0, 0, loc), true}, // Saturday too
		{time.Date(2026, 12, 16, 4, 0, 0, 0, loc), false},
	} {
		until, quiet := c.Collector.QuietUntil(tc.t)
		if quiet != tc.quiet {
			t.Errorf("QuietUntil(%v) quiet = %v", tc.t, quiet)
		}
		if quiet && (until.Hour() != 4 || until.Minute() != 0 || until.Day() != tc.t.Day()) {
			t.Errorf("QuietUntil(%v) until = %v", tc.t, until)
		}
	}
	if len(c.Collector.DBTiers["corridor"].Windows) != 6 {
		t.Errorf("corridor windows = %v", c.Collector.DBTiers["corridor"].Windows)
	}
}

func TestProfileDefaultsAndWindows(t *testing.T) {
	p, err := LoadProfile(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Home != "nuertingen" || p.Work != "dobelstrasse" {
		t.Errorf("defaults = %+v", p)
	}
	loc, _ := time.LoadLocation("Europe/Berlin")
	if p.ActiveDirection(time.Date(2026, 12, 16, 7, 0, 0, 0, loc)) != ToWork ||
		p.ActiveDirection(time.Date(2026, 12, 16, 17, 0, 0, 0, loc)) != ToHome ||
		p.ActiveDirection(time.Date(2026, 12, 16, 12, 0, 0, 0, loc)) != "" {
		t.Error("windows not applied")
	}
	if _, err := LoadProfile("../../config/profile.example.yaml"); err != nil {
		t.Errorf("example profile invalid: %v", err)
	}
	path := filepath.Join(t.TempDir(), "profile.yaml")
	if err := os.WriteFile(path, []byte("home: a\nwork: b\nwalk_to_platform: {a: 10m, c: 4m}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err = LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.WorkLeave != "b" {
		t.Errorf("work_leave defaults to work, got %q", p.WorkLeave)
	}
	if p.Door("a") != "home" || p.Door("b") != "office" || p.Door("x") != "" {
		t.Error("doors")
	}
}

func TestNetworkValidation(t *testing.T) {
	two := Duration(2 * time.Minute)
	ok := Network{
		Transfers: []TransferRule{{ID: "default", Normal: two}, {ID: "hbf", Station: "hbf", Normal: two}},
		Footpaths: []Footpath{{ID: "klett-hbf", From: "klett", To: "hbf", Normal: two}},
	}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Network{
		{Transfers: []TransferRule{{ID: "hbf", Station: "hbf", Normal: two}}},                                           // no general rule
		{Transfers: []TransferRule{{ID: "default", Normal: two}, {ID: "default2"}}},                                     // two general rules, no time
		{Transfers: []TransferRule{{ID: "default", Normal: two}, {ID: "x", Platforms: [][]string{{"1"}}, Normal: two}}}, // one group
		{Transfers: ok.Transfers, Footpaths: []Footpath{{ID: "hbf", From: "a", To: "b", Normal: two}}},                  // duplicate id
	}
	for i, n := range bad {
		if err := n.validate(); err == nil {
			t.Errorf("case %d: no error", i)
		}
	}
}

func TestScopeCoveredBy(t *testing.T) {
	base := []ScopeStation{{Key: "hbf", EVA: 1, Tiers: []string{TierHbf}}}
	good := append(slicesClone(base), ScopeStation{Key: "tief", EVA: 2, CoveredBy: "hbf", Tiers: []string{TierHbf}})
	if err := ValidateScope(good); err != nil {
		t.Fatal(err)
	}
	bad := append(slicesClone(base), ScopeStation{Key: "tief", EVA: 2, CoveredBy: "nowhere", Tiers: []string{TierHbf}})
	if err := ValidateScope(bad); err == nil {
		t.Error("covered_by an unknown station accepted")
	}
}

func slicesClone[T any](s []T) []T { return append([]T(nil), s...) }
