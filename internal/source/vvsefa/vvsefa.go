// Package vvsefa is a client and parser for the public VVS EFA endpoints: the departure monitor
// (Stadtbahn real-time data) and the ADDINFO disruption feed.
//
// The endpoints are undocumented and have no published terms of use. Poll slowly and honestly; switch
// to the official VVS GTFS-RT/TRIAS feeds once access is granted.
package vvsefa

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/fetch"
	"github.com/k1tesurfen/gleisgeist/internal/model"
)

const Source = "vvs-efa"

// Endpoints (archive names).
const (
	EndpointDepartures  = "departures"
	EndpointDisruptions = "addinfo"
)

type Client struct {
	BaseURL string // https://www3.vvs.de
	Fetch   *fetch.Client
}

// Departures fetches the departure monitor of a stop (global id, e.g. de:08111:6112).
func (c *Client) Departures(ctx context.Context, stopID string, limit int) ([]byte, error) {
	q := url.Values{}
	q.Set("outputFormat", "rapidJSON")
	q.Set("mode", "direct")
	q.Set("type_dm", "any")
	q.Set("name_dm", stopID)
	q.Set("useRealtime", "1")
	q.Set("limit", strconv.Itoa(limit))
	q.Set("deleteAssignedStops_dm", "1")
	q.Set("locationServerActive", "1")
	q.Set("depType", "stopEvents")
	q.Set("itdDateTimeDepArr", "dep")
	u := strings.TrimRight(c.BaseURL, "/") + "/vvs/widget/XML_DM_REQUEST?" + q.Encode()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Fetch.Do(ctx, EndpointDepartures, map[string]any{"stop": stopID, "limit": limit}, req)
}

// Disruptions fetches all current disruption messages.
func (c *Client) Disruptions(ctx context.Context) ([]byte, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/mngvvs/XML_ADDINFO_REQUEST?outputFormat=rapidJSON&filterPublicationStatus=current"
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return c.Fetch.Do(ctx, EndpointDisruptions, map[string]any{"filterPublicationStatus": "current"}, req)
}

// --- parsing ---

type info struct {
	ID         string `json:"id"`
	Priority   string `json:"priority"`
	Timestamps struct {
		Validity []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"validity"`
	} `json:"timestamps"`
	InfoLinks []struct {
		URLText  string `json:"urlText"`
		Subtitle string `json:"subtitle"`
		Content  string `json:"content"`
	} `json:"infoLinks"`
	Properties struct {
		AlertCause   string `json:"AlertCause"`
		ProviderCode string `json:"providerCode"`
	} `json:"properties"`
	Affected struct {
		Lines []struct {
			Number string `json:"number"`
		} `json:"lines"`
	} `json:"affected"`
}

func (i *info) disruption() model.Disruption {
	d := model.Disruption{ID: "vvs:" + i.ID, Source: "vvs", Cause: i.Properties.AlertCause, Priority: i.Priority,
		Provider: i.Properties.ProviderCode}
	if len(i.InfoLinks) > 0 {
		l := i.InfoLinks[0]
		d.Title = l.URLText
		if d.Title == "" {
			d.Title = l.Subtitle
		}
		d.Text = l.Content
	}
	seen := map[string]bool{}
	for _, l := range i.Affected.Lines {
		if l.Number != "" && !seen[l.Number] {
			seen[l.Number] = true
			d.Lines = append(d.Lines, l.Number)
		}
	}
	if len(i.Timestamps.Validity) > 0 {
		v := i.Timestamps.Validity[0]
		if t, err := time.Parse(time.RFC3339, v.From); err == nil {
			d.ValidFrom = &t
		}
		if t, err := time.Parse(time.RFC3339, i.Timestamps.Validity[len(i.Timestamps.Validity)-1].To); err == nil {
			d.ValidTo = &t
		}
	}
	return d
}

type stopEvent struct {
	RealtimeStatus       []string `json:"realtimeStatus"`
	IsRealtimeControlled bool     `json:"isRealtimeControlled"`
	IsCancelled          bool     `json:"isCancelled"`
	Location             struct {
		ID         string `json:"id"`
		Properties struct {
			Platform            string `json:"platform"`
			PlatformName        string `json:"platformName"`
			PlannedPlatformName string `json:"plannedPlatformName"`
		} `json:"properties"`
		Parent struct {
			ID string `json:"id"`
		} `json:"parent"`
	} `json:"location"`
	DepartureTimePlanned   string `json:"departureTimePlanned"`
	DepartureTimeEstimated string `json:"departureTimeEstimated"`
	Transportation         struct {
		ID     string `json:"id"`
		Number string `json:"number"`
		// DisassembledName is the plain line ("U7"). Depot runs carry only "U" in number.
		DisassembledName string `json:"disassembledName"`
		Product          struct {
			Name string `json:"name"`
		} `json:"product"`
		Operator struct {
			Name string `json:"name"`
		} `json:"operator"`
		Destination struct {
			ID string `json:"id"`
		} `json:"destination"`
		Origin struct {
			ID string `json:"id"`
		} `json:"origin"`
		Properties struct {
			TripCode int `json:"tripCode"`
		} `json:"properties"`
	} `json:"transportation"`
	Properties struct {
		AVMSTripID string `json:"AVMSTripID"`
	} `json:"properties"`
	Infos []info `json:"infos"`
}

// ParseDepartures turns a departure monitor response into normalized records. loc is the local time
// zone used for service dates.
func ParseDepartures(body []byte, seenAt time.Time, loc *time.Location) (*model.Batch, error) {
	var r struct {
		StopEvents []stopEvent `json:"stopEvents"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("vvs departures: decode: %w", err)
	}
	b := &model.Batch{SeenAt: seenAt}
	seenJourney := map[string]bool{}
	seenInfo := map[string]bool{}
	for _, e := range r.StopEvents {
		sched, err := time.Parse(time.RFC3339, e.DepartureTimePlanned)
		if err != nil {
			continue
		}
		stop := e.Location.Parent.ID
		if stop == "" {
			stop = e.Location.ID
		}
		t := e.Transportation
		day := sched.In(loc)
		date := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		trip := e.Properties.AVMSTripID
		if trip == "" {
			trip = strings.ReplaceAll(t.ID, " ", "") + "#" + strconv.Itoa(t.Properties.TripCode)
		}
		line := t.DisassembledName
		if line == "" {
			line = t.Number
		}
		jid := "vvs:" + date.Format("20060102") + ":" + trip
		if !seenJourney[jid] {
			seenJourney[jid] = true
			b.Journeys = append(b.Journeys, model.Journey{
				ID: jid, Source: "vvs", ServiceDate: date, Type: productType(t.Product.Name), Category: t.Product.Name,
				Line: line, Number: trip, Operator: t.Operator.Name, Origin: t.Origin.ID, Destination: t.Destination.ID,
			})
		}
		ev := model.StopEvent{
			JourneyID: jid, Stop: stop, Kind: model.Departure, Sched: sched, RT: sched, TimeType: model.TimeSchedule,
			PlatformSched: e.Location.Properties.PlannedPlatformName, PlatformRT: e.Location.Properties.PlatformName,
			CauseCodes: []int32{}, Disruptions: []string{},
		}
		if est, err := time.Parse(time.RFC3339, e.DepartureTimeEstimated); err == nil {
			ev.RT, ev.TimeType = est, model.TimeEstimated
		}
		ev.Cancelled = e.IsCancelled
		for _, s := range e.RealtimeStatus {
			if strings.Contains(strings.ToUpper(s), "CANCEL") {
				ev.Cancelled = true
			}
		}
		for i := range e.Infos {
			d := e.Infos[i].disruption()
			ev.Disruptions = append(ev.Disruptions, d.ID)
			if !seenInfo[d.ID] {
				seenInfo[d.ID] = true
				b.Disruptions = append(b.Disruptions, d)
			}
		}
		b.Events = append(b.Events, ev)
	}
	return b, nil
}

// ParseDisruptions turns an ADDINFO response into disruption records.
func ParseDisruptions(body []byte, seenAt time.Time) (*model.Batch, error) {
	var r struct {
		Infos struct {
			Current []info `json:"current"`
		} `json:"infos"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("vvs addinfo: decode: %w", err)
	}
	b := &model.Batch{SeenAt: seenAt}
	for i := range r.Infos.Current {
		b.Disruptions = append(b.Disruptions, r.Infos.Current[i].disruption())
	}
	return b, nil
}

func productType(name string) string {
	switch strings.ToLower(name) {
	case "stadtbahn":
		return "STADTBAHN"
	case "bus", "regionalbus", "nachtbus", "schnellbus":
		return "BUS"
	case "s-bahn":
		return "CITY_TRAIN"
	case "zahnradbahn", "seilbahn":
		return "STADTBAHN"
	default:
		return strings.ToUpper(name)
	}
}
