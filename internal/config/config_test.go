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
	if c.HTTP.Timeout.D() != 15*time.Second {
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
