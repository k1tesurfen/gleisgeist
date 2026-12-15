package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// Profile is the personal part of the configuration. It lives in a git-ignored file.
type Profile struct {
	Home           string              `yaml:"home"`
	Work           string              `yaml:"work"`
	WalkToPlatform map[string]Duration `yaml:"walk_to_platform"`
	Windows        map[string]Window   `yaml:"windows"` // "to_work", "to_home"
}

// Window is a travel window in local time ("HH:MM").
type Window struct {
	From  string `yaml:"from"`
	To    string `yaml:"to"`
	Usual string `yaml:"usual"`
}

// Directions of travel.
const (
	ToWork = "to_work"
	ToHome = "to_home"
)

// DefaultProfile is used when no profile file exists.
func DefaultProfile() *Profile {
	return &Profile{
		Home: "nuertingen",
		Work: "dobelstrasse",
		Windows: map[string]Window{
			ToWork: {From: "06:00", To: "10:00"},
			ToHome: {From: "16:00", To: "19:00"},
		},
	}
}

// LoadProfile reads the profile, falling back to DefaultProfile when the file does not exist.
func LoadProfile(path string) (*Profile, error) {
	p := DefaultProfile()
	if path == "" {
		return p, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := decodeStrict(raw, p); err != nil {
		return nil, fmt.Errorf("profile %s: %w", path, err)
	}
	for dir, w := range p.Windows {
		if _, err := parseClockRange(w.From + "-" + w.To); err != nil {
			return nil, fmt.Errorf("profile %s: window %s: %w", path, dir, err)
		}
	}
	return p, nil
}

// Walk returns the walking time to the platform at a station (0 if unknown).
func (p *Profile) Walk(station string) time.Duration { return p.WalkToPlatform[station].D() }

// InWindow reports whether t (local time) is inside the travel window of the direction on a weekday.
func (p *Profile) InWindow(dir string, t time.Time) bool {
	w, ok := p.Windows[dir]
	if !ok {
		return false
	}
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	r, err := parseClockRange(w.From + "-" + w.To)
	if err != nil {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	return m >= r.from && m < r.to
}

// ActiveDirection returns the direction whose window contains t, or "".
func (p *Profile) ActiveDirection(t time.Time) string {
	for _, d := range []string{ToWork, ToHome} {
		if p.InWindow(d, t) {
			return d
		}
	}
	return ""
}
