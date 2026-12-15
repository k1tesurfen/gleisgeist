package dbstada

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/k1tesurfen/gleisgeist/internal/fetch"
)

// Trimmed real response for Nürtingen (2026-12-15).
const nuertingen = `{"offset":0,"limit":10000,"total":1,"result":[{"number":4612,"ifopt":"de:08116:2931","name":"Nürtingen",
"evaNumbers":[{"number":8004488,"geographicCoordinates":{"type":"Point","coordinates":[9.34280187,48.6280656]},"isMain":true}],
"ril100Identifiers":[{"rilIdentifier":"TNU","isMain":true}]}]}`

func TestStationByEVA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/station-data/v2/stations" || r.URL.Query().Get("eva") != "8004488" {
			t.Errorf("unexpected request %s", r.URL)
		}
		if r.Header.Get("DB-Client-Id") != "id" || r.Header.Get("DB-Api-Key") != "key" {
			t.Error("credentials not sent")
		}
		w.Write([]byte(nuertingen))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/", ClientID: "id", APIKey: "key", Fetch: &fetch.Client{Source: Source, HTTP: srv.Client()}}
	st, err := c.StationByEVA(context.Background(), 8004488)
	if err != nil {
		t.Fatal(err)
	}
	want := Station{Number: 4612, Name: "Nürtingen", IFOPT: "de:08116:2931", EVA: 8004488, RIL100: "TNU", Lat: 48.6280656, Lon: 9.34280187}
	if *st != want {
		t.Errorf("got %+v\nwant %+v", *st, want)
	}
}

func TestParseStationNotFound(t *testing.T) {
	if _, err := parseStation([]byte(`{"result":[]}`), 1); err == nil {
		t.Error("expected not found")
	}
}
