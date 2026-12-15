// Package dbstada is a client for the DB StaDa (Station Data) API on the DB API Marketplace.
package dbstada

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/k1tesurfen/gleisgeist/internal/fetch"
)

const Source = "db-stada"

// Client queries StaDa. Credentials are sent as DB-Client-Id and DB-Api-Key headers.
type Client struct {
	BaseURL  string // e.g. https://apis.deutschebahn.com/db-api-marketplace/apis
	ClientID string
	APIKey   string
	Fetch    *fetch.Client
}

// Station is the subset of a StaDa station that Gleisgeist uses.
type Station struct {
	Number int     // StaDa station number
	Name   string  //
	IFOPT  string  // global stop id
	EVA    int     // main EVA number
	RIL100 string  // main RIL100 code
	Lat    float64 // coordinates of the main EVA number
	Lon    float64
}

type point struct {
	Coordinates []float64 `json:"coordinates"` // [lon, lat]
}

type stationsResponse struct {
	Result []struct {
		Number     int    `json:"number"`
		Name       string `json:"name"`
		IFOPT      string `json:"ifopt"`
		EvaNumbers []struct {
			Number int   `json:"number"`
			IsMain bool  `json:"isMain"`
			Coords point `json:"geographicCoordinates"`
		} `json:"evaNumbers"`
		RIL100 []struct {
			Identifier string `json:"rilIdentifier"`
			IsMain     bool   `json:"isMain"`
		} `json:"ril100Identifiers"`
	} `json:"result"`
}

// StationByEVA looks up the station that owns the given EVA number.
func (c *Client) StationByEVA(ctx context.Context, eva int) (*Station, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/station-data/v2/stations?eva=" + url.QueryEscape(strconv.Itoa(eva))
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("DB-Client-Id", c.ClientID)
	req.Header.Set("DB-Api-Key", c.APIKey)

	body, err := c.Fetch.Do(ctx, "stations", map[string]int{"eva": eva}, req)
	if err != nil {
		return nil, fmt.Errorf("stada eva %d: %w", eva, err)
	}
	return parseStation(body, eva)
}

func parseStation(body []byte, eva int) (*Station, error) {
	var r stationsResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("stada eva %d: decode: %w", eva, err)
	}
	for _, s := range r.Result {
		for _, e := range s.EvaNumbers {
			if e.Number != eva {
				continue
			}
			st := &Station{Number: s.Number, Name: s.Name, IFOPT: s.IFOPT, EVA: eva}
			if len(e.Coords.Coordinates) == 2 {
				st.Lon, st.Lat = e.Coords.Coordinates[0], e.Coords.Coordinates[1]
			}
			for _, r := range s.RIL100 {
				if r.IsMain || st.RIL100 == "" {
					st.RIL100 = r.Identifier
				}
			}
			return st, nil
		}
	}
	return nil, fmt.Errorf("stada eva %d: not found", eva)
}
