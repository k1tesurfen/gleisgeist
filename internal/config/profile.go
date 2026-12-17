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
	Home string `yaml:"home"`
	// Work is the stop you arrive at on the way to work.
	Work string `yaml:"work"`
	// WorkLeave is the stop you leave from on the way home (default: Work).
	WorkLeave string `yaml:"work_leave"`
	// WalkToPlatform is the walking time between the door (home or office) and the platform, per
	// station key, in both directions. These are estimates: measurements of the door walks replace them.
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
		return p.complete(), nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return p.complete(), nil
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
	return p.complete(), nil
}

// LeaveStop is the stop the way home starts at: WorkLeave, or Work when unset.
func (p *Profile) LeaveStop() string {
	if p.WorkLeave != "" {
		return p.WorkLeave
	}
	return p.Work
}

// complete fills in derived defaults.
func (p *Profile) complete() *Profile {
	if p.WorkLeave == "" {
		p.WorkLeave = p.Work
	}
	return p
}

// Door names the door a station is walked to from: "home" for the home station, "office" for the
// work stops, "" otherwise.
func (p *Profile) Door(station string) string {
	switch station {
	case "":
		return ""
	case p.Home:
		return "home"
	case p.Work, p.LeaveStop():
		return "office"
	}
	return ""
}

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
