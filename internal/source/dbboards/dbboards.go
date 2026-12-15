// Package dbboards is a client and parser for DB OpenBoards (DB API Marketplace, DB InfraGO): departure
// and arrival boards with real-time data, cause codes and disruptions.
package dbboards

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/k1tesurfen/gleisgeist/internal/fetch"
	"github.com/k1tesurfen/gleisgeist/internal/model"
)

const Source = "db-openboards"

// Endpoints.
const (
	Departures = "departures"
	Arrivals   = "arrivals"
)

// Limits found by probing (see docs/PLAN.md).
const (
	WindowLength      = 30 * time.Minute
	maxEntriesPerType = 50
	maxViaStops       = 99
)

// Client fetches boards. Credentials are sent as DB-Client-Id and DB-Api-Key headers.
type Client struct {
	BaseURL  string
	ClientID string
	APIKey   string
	Fetch    *fetch.Client
}

// Request is the JSON body of a board request.
type Request struct {
	StopPlaceOrStation struct {
		EvaNumbers []string `json:"evaNumbers"`
	} `json:"stopPlaceOrStation"`
	TimeWindow struct {
		TimeStart string `json:"timeStart"`
	} `json:"timeWindow"`
	MaxViaStops                int      `json:"maxViaStops"`
	MaxEntriesPerTransportType int      `json:"maxEntriesPerTransportType"`
	Languages                  []string `json:"languages"`
}

// NewRequest builds a request for the 30-minute window starting at start.
func NewRequest(eva int, start time.Time) Request {
	var r Request
	r.StopPlaceOrStation.EvaNumbers = []string{strconv.Itoa(eva)}
	r.TimeWindow.TimeStart = start.Format(time.RFC3339)
	r.MaxViaStops = maxViaStops
	r.MaxEntriesPerTransportType = maxEntriesPerType
	r.Languages = []string{"deu"}
	return r
}

// Board fetches one board (endpoint Departures or Arrivals). The response is archived by Fetch.
func (c *Client) Board(ctx context.Context, endpoint string, r Request) ([]byte, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/open-boards/v1/" + endpoint
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("DB-Client-Id", c.ClientID)
	req.Header.Set("DB-Api-Key", c.APIKey)
	return c.Fetch.Do(ctx, endpoint, r, req)
}

// --- parsing ---

type description struct {
	Language  string `json:"language"`
	Text      string `json:"text"`
	TextShort string `json:"textShort"`
}

type transport struct {
	AdministrationID   string `json:"administrationId"`
	Category           string `json:"category"`
	JourneyDescription string `json:"journeyDescription"`
	JourneyNumber      int    `json:"journeyNumber"`
	Line               struct {
		Name string `json:"name"`
	} `json:"line"`
	Type string `json:"type"`
}

type stopRef struct {
	EvaNumber string `json:"evaNumber"`
}

type item struct {
	EvaNumber   string `json:"evaNumber"`
	JourneyID   string `json:"journeyId"`
	JourneyInfo struct {
		Origin             stopRef   `json:"origin"`
		Destination        stopRef   `json:"destination"`
		ScheduledStartTime string    `json:"scheduledStartTime"`
		TransportAtStart   transport `json:"transportAtStart"`
		Type               string    `json:"type"`
	} `json:"journeyInfo"`
	Messages []int `json:"messages"`
	Platform struct {
		Name string `json:"name"`
	} `json:"platform"`
	PlatformSchedule struct {
		Name string `json:"name"`
	} `json:"platformSchedule"`
	Time         string    `json:"time"`
	TimeSchedule string    `json:"timeSchedule"`
	TimeType     string    `json:"timeType"`
	Transport    transport `json:"transport"`
	TravelsWith  []struct {
		JourneyID string `json:"journeyID"`
	} `json:"travelsWith"`
}

// knownKeys are item fields that are modelled or deliberately ignored. Everything else lands in
// StopEvent.Extra, so fields like cancellation flags are kept even before the parser knows them.
var knownKeys = map[string]bool{
	"evaNumber": true, "journeyId": true, "journeyInfo": true, "messages": true, "platform": true,
	"platformSchedule": true, "time": true, "timeSchedule": true, "timeType": true, "transport": true,
	"travelsWith": true, "departureId": true, "arrivalId": true, "vehicleSequenceAvailable": true,
}

// cancelKeys are field names that, when true, mark a stop event as cancelled.
var cancelKeys = []string{"canceled", "cancelled", "isCanceled", "isCancelled", "cancellation"}

type response struct {
	Administrations []struct {
		AdministrationID string `json:"administrationId"`
		OperatorName     string `json:"operatorName"`
	} `json:"administrations"`
	Departures []json.RawMessage `json:"departures"`
	Arrivals   []json.RawMessage `json:"arrivals"`
	Messages   struct {
		Disruptions []struct {
			Cause           string        `json:"cause"`
			Effect          string        `json:"effect"`
			Descriptions    []description `json:"descriptions"`
			DisplayPriority int           `json:"displayPriority"`
			DisruptionID    string        `json:"disruptionID"`
			MessageID       int           `json:"messageID"`
		} `json:"disruptions"`
		RisCauseCodes []struct {
			Code         string        `json:"code"`
			Descriptions []description `json:"descriptions"`
			MessageID    int           `json:"messageID"`
		} `json:"risCauseCodes"`
	} `json:"messages"`
}

// Parse turns one board response into normalized records. endpoint is Departures or Arrivals.
func Parse(body []byte, endpoint string, seenAt time.Time) (*model.Batch, error) {
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("openboards: decode: %w", err)
	}
	kind, items := byte(model.Departure), r.Departures
	if endpoint == Arrivals {
		kind, items = model.Arrival, r.Arrivals
	}

	b := &model.Batch{SeenAt: seenAt}
	operators := map[string]string{}
	for _, a := range r.Administrations {
		operators[a.AdministrationID] = a.OperatorName
	}
	causes := map[int]int32{}
	for _, c := range r.Messages.RisCauseCodes {
		code, err := strconv.Atoi(c.Code)
		if err != nil {
			continue
		}
		causes[c.MessageID] = int32(code)
		b.Causes = append(b.Causes, model.CauseCode{Code: int32(code), Text: german(c.Descriptions).Text})
	}
	disruptions := map[int]string{}
	for _, d := range r.Messages.Disruptions {
		id := "db:" + d.DisruptionID
		disruptions[d.MessageID] = id
		desc := german(d.Descriptions)
		b.Disruptions = append(b.Disruptions, model.Disruption{
			ID: id, Source: "db", Cause: d.Cause, Effect: d.Effect, Priority: strconv.Itoa(d.DisplayPriority),
			Title: desc.TextShort, Text: desc.Text,
		})
	}

	seenJourney := map[string]bool{}
	for _, raw := range items {
		var it item
		if err := json.Unmarshal(raw, &it); err != nil {
			return nil, fmt.Errorf("openboards: decode item: %w", err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("openboards: decode item fields: %w", err)
		}
		if it.JourneyID == "" || it.EvaNumber == "" {
			continue
		}
		sched, err1 := time.Parse(time.RFC3339, it.TimeSchedule)
		rt, err2 := time.Parse(time.RFC3339, it.Time)
		if err1 != nil {
			continue
		}
		if err2 != nil {
			rt = sched
		}

		jid := "db:" + it.JourneyID
		if !seenJourney[jid] {
			seenJourney[jid] = true
			b.Journeys = append(b.Journeys, journey(jid, &it, operators))
		}

		ev := model.StopEvent{
			JourneyID: jid, Stop: it.EvaNumber, Kind: kind, Sched: sched, RT: rt, TimeType: it.TimeType,
			PlatformSched: it.PlatformSchedule.Name, PlatformRT: it.Platform.Name,
			CauseCodes: []int32{}, Disruptions: []string{},
		}
		if ev.TimeType == "" {
			ev.TimeType = model.TimeSchedule
		}
		for _, m := range it.Messages {
			if c, ok := causes[m]; ok {
				ev.CauseCodes = append(ev.CauseCodes, c)
			}
			if d, ok := disruptions[m]; ok {
				ev.Disruptions = append(ev.Disruptions, d)
			}
		}
		for k, v := range fields {
			if knownKeys[k] {
				continue
			}
			var val any
			if json.Unmarshal(v, &val) == nil {
				if ev.Extra == nil {
					ev.Extra = map[string]any{}
				}
				ev.Extra[k] = val
			}
		}
		ev.Cancelled = isCancelled(ev.Extra, ev.TimeType)
		b.Events = append(b.Events, ev)
	}
	return b, nil
}

func journey(id string, it *item, operators map[string]string) model.Journey {
	t := it.Transport
	line := t.Line.Name
	if line == "" {
		line = t.JourneyDescription
	}
	j := model.Journey{
		ID: id, Source: "db", Type: t.Type, Category: t.Category, Line: line,
		Number: strconv.Itoa(t.JourneyNumber), Operator: operators[t.AdministrationID],
		Origin: it.JourneyInfo.Origin.EvaNumber, Destination: it.JourneyInfo.Destination.EvaNumber,
	}
	for _, w := range it.TravelsWith {
		if w.JourneyID != "" {
			j.TravelsWith = append(j.TravelsWith, "db:"+w.JourneyID)
		}
	}
	// The journeyId starts with the service date (YYYYMMDD).
	if d, err := time.Parse("20060102", strings.SplitN(it.JourneyID, "-", 2)[0]); err == nil {
		j.ServiceDate = d
	} else if s, err := time.Parse(time.RFC3339, it.JourneyInfo.ScheduledStartTime); err == nil {
		j.ServiceDate = time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC)
	}
	return j
}

func isCancelled(extra map[string]any, timeType string) bool {
	if strings.HasPrefix(strings.ToUpper(timeType), "CANCEL") {
		return true
	}
	for _, k := range cancelKeys {
		if v, ok := extra[k].(bool); ok && v {
			return true
		}
	}
	return false
}

func german(ds []description) description {
	for _, d := range ds {
		if d.Language == "deu" {
			return d
		}
	}
	if len(ds) > 0 {
		return ds[0]
	}
	return description{}
}
