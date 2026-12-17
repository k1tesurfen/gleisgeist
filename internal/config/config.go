// Package config loads the Gleisgeist configuration file, the station scope and the secrets from the
// environment.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"go.yaml.in/yaml/v3"
)

// Environment variables holding secrets. Secrets never live in config files.
const (
	EnvDatabaseURL = "GLEISGEIST_DATABASE_URL"
	EnvDBClientID  = "DB_CLIENT_ID"
	EnvDBAPIKey    = "DB_API_KEY"
)

// Duration is a time.Duration that unmarshals from strings like "15s".
type Duration time.Duration

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

type Config struct {
	Timezone     string `yaml:"timezone"`
	StationsFile string `yaml:"stations_file"`
	HTTP         struct {
		UserAgent string   `yaml:"user_agent"`
		Timeout   Duration `yaml:"timeout"`
	} `yaml:"http"`
	Sources struct {
		DB struct {
			BaseURL     string   `yaml:"base_url"`
			MinInterval Duration `yaml:"min_interval"`
		} `yaml:"db"`
		VVS struct {
			BaseURL     string   `yaml:"base_url"`
			MinInterval Duration `yaml:"min_interval"`
		} `yaml:"vvs"`
	} `yaml:"sources"`
	Collector Collector `yaml:"collector"`
	Server    Server    `yaml:"server"`
	Network   Network   `yaml:"network"`
	// ProfileFile is the personal profile (git-ignored). Optional.
	ProfileFile string `yaml:"profile_file"`

	// Filled from the environment.
	DatabaseURL string `yaml:"-"`
	DBClientID  string `yaml:"-"`
	DBAPIKey    string `yaml:"-"`

	// Location is the parsed Timezone.
	Location *time.Location `yaml:"-"`
}

// Load reads the config file at path, applies defaults and reads secrets from the environment.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := decodeStrict(raw, c); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	c.applyDefaults()
	if c.StationsFile != "" && !filepath.IsAbs(c.StationsFile) {
		c.StationsFile = filepath.Join(filepath.Dir(path), c.StationsFile)
	}
	if c.ProfileFile != "" && !filepath.IsAbs(c.ProfileFile) {
		c.ProfileFile = filepath.Join(filepath.Dir(path), c.ProfileFile)
	}
	if err := c.Collector.validate(); err != nil {
		return nil, fmt.Errorf("config %s: collector: %w", path, err)
	}
	if err := c.Network.validate(); err != nil {
		return nil, fmt.Errorf("config %s: network: %w", path, err)
	}
	// Deployment overrides (Docker): listen address and profile location.
	if v := os.Getenv("GLEISGEIST_LISTEN"); v != "" {
		c.Server.Listen = v
	}
	if v := os.Getenv("GLEISGEIST_PROFILE"); v != "" {
		c.ProfileFile = v
	}
	c.DatabaseURL = os.Getenv(EnvDatabaseURL)
	c.DBClientID = os.Getenv(EnvDBClientID)
	c.DBAPIKey = os.Getenv(EnvDBAPIKey)

	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("config %s: timezone: %w", path, err)
	}
	c.Location = loc
	return c, nil
}

func (c *Config) applyDefaults() {
	if c.Timezone == "" {
		c.Timezone = "Europe/Berlin"
	}
	if c.StationsFile == "" {
		c.StationsFile = "stations.yaml"
	}
	if c.HTTP.UserAgent == "" {
		c.HTTP.UserAgent = "gleisgeist"
	}
	if c.HTTP.Timeout == 0 {
		c.HTTP.Timeout = Duration(15 * time.Second)
	}
	if c.Sources.DB.BaseURL == "" {
		c.Sources.DB.BaseURL = "https://apis.deutschebahn.com/db-api-marketplace/apis"
	}
	if c.Sources.DB.MinInterval == 0 {
		c.Sources.DB.MinInterval = Duration(time.Second)
	}
	if c.Sources.VVS.BaseURL == "" {
		c.Sources.VVS.BaseURL = "https://www3.vvs.de"
	}
	if c.Sources.VVS.MinInterval == 0 {
		c.Sources.VVS.MinInterval = Duration(2 * time.Second)
	}
	cc := &c.Collector
	if cc.VVSDepartures.High == 0 {
		cc.VVSDepartures.High = Duration(time.Minute)
	}
	if cc.VVSDepartures.Low == 0 {
		cc.VVSDepartures.Low = Duration(10 * time.Minute)
	}
	if cc.VVSDisruptions == 0 {
		cc.VVSDisruptions = Duration(5 * time.Minute)
	}
	if cc.Boost.Interval == 0 {
		cc.Boost.Interval = Duration(20 * time.Second)
	}
	if cc.Boost.Duration == 0 {
		cc.Boost.Duration = Duration(10 * time.Minute)
	}
	if len(c.Network.Transfers) == 0 {
		c.Network.Transfers = []TransferRule{{ID: "default", Label: "Change trains", Normal: Duration(2 * time.Minute)}}
	}
	if c.Server.Listen == "" {
		c.Server.Listen = "127.0.0.1:8080"
	}
}

// RequireDatabase reports a clear error when no database URL is configured.
func (c *Config) RequireDatabase() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("%s is not set", EnvDatabaseURL)
	}
	return nil
}

// RequireDBCredentials reports a clear error when the DB API Marketplace credentials are missing.
func (c *Config) RequireDBCredentials() error {
	var missing []string
	if c.DBClientID == "" {
		missing = append(missing, EnvDBClientID)
	}
	if c.DBAPIKey == "" {
		missing = append(missing, EnvDBAPIKey)
	}
	if len(missing) > 0 {
		return fmt.Errorf("DB API credentials missing: %v not set", missing)
	}
	return nil
}

// Tiers of the collection scope.
const (
	TierCorridor = "corridor"
	TierHbf      = "hbf"
	TierLastMile = "lastmile"
	TierFullRun  = "fullrun"
)

var validTiers = map[string]bool{TierCorridor: true, TierHbf: true, TierLastMile: true, TierFullRun: true}

var keyPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ScopeStation is one entry of the station scope file.
type ScopeStation struct {
	Key   string   `yaml:"key"`
	Name  string   `yaml:"name"`
	EVA   int      `yaml:"eva"`
	IFOPT string   `yaml:"ifopt"`
	Tiers []string `yaml:"tiers"`
	// CoveredBy names the station whose board already delivers this station's events (Stuttgart Hbf
	// returns the S-Bahn station below it as well). Such a station is mapped but not polled.
	CoveredBy string `yaml:"covered_by"`
}

// LoadScope reads and validates the station scope file.
func LoadScope(path string) ([]ScopeStation, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Stations []ScopeStation `yaml:"stations"`
	}
	if err := decodeStrict(raw, &f); err != nil {
		return nil, fmt.Errorf("scope %s: %w", path, err)
	}
	if err := ValidateScope(f.Stations); err != nil {
		return nil, fmt.Errorf("scope %s: %w", path, err)
	}
	return f.Stations, nil
}

// ValidateScope checks keys, ids and tiers of a station scope.
func ValidateScope(stations []ScopeStation) error {
	if len(stations) == 0 {
		return errors.New("no stations")
	}
	var errs []error
	keys := map[string]bool{}
	for _, s := range stations {
		keys[s.Key] = true
	}
	seen := map[string]bool{}
	evas := map[int]bool{}
	for i, s := range stations {
		where := fmt.Sprintf("station %d (%q)", i+1, s.Key)
		if !keyPattern.MatchString(s.Key) {
			errs = append(errs, fmt.Errorf("%s: key must be lowercase words joined by '-'", where))
		}
		if seen[s.Key] {
			errs = append(errs, fmt.Errorf("%s: duplicate key", where))
		}
		seen[s.Key] = true
		if s.CoveredBy != "" && (!keys[s.CoveredBy] || s.CoveredBy == s.Key || s.EVA == 0) {
			errs = append(errs, fmt.Errorf("%s: covered_by must name another station and needs an eva", where))
		}
		if s.EVA == 0 && s.IFOPT == "" {
			errs = append(errs, fmt.Errorf("%s: needs eva or ifopt", where))
		}
		if s.EVA == 0 && s.Name == "" {
			errs = append(errs, fmt.Errorf("%s: stations without eva need a name", where))
		}
		if s.EVA != 0 {
			if evas[s.EVA] {
				errs = append(errs, fmt.Errorf("%s: duplicate eva %d", where, s.EVA))
			}
			evas[s.EVA] = true
		}
		if len(s.Tiers) == 0 {
			errs = append(errs, fmt.Errorf("%s: no tiers", where))
		}
		for _, t := range s.Tiers {
			if !validTiers[t] {
				errs = append(errs, fmt.Errorf("%s: unknown tier %q", where, t))
			}
		}
	}
	return errors.Join(errs...)
}

func decodeStrict(raw []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	return dec.Decode(out)
}
