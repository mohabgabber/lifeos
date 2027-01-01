package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHomeWeatherLocation(t *testing.T) {
	city := weatherCity{Name: "Cairo", Country: "Egypt", Zone: "Africa/Cairo", Latitude: 30.063, Longitude: 31.25}
	if !city.valid() {
		t.Fatal("valid city rejected")
	}
	broken := city
	broken.Zone = "Mars/City"
	if broken.valid() {
		t.Fatal("unknown zone accepted")
	}
	broken = city
	broken.Longitude = -181
	if broken.valid() {
		t.Fatal("invalid location accepted")
	}
	now := time.Date(2025, 1, 12, 22, 5, 0, 0, time.UTC)
	prefs := preferences{WeatherCity: &city, TimeZone: "UTC"}
	if quoteForDay("one", prefs, now) != quoteForDay("one", prefs, now.Add(8*time.Hour)) {
		t.Fatal("quote changed within a local day")
	}
}

func TestHomeWeatherPreferences(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 1)}
	api := s.handler()
	call := func(actor, method, route string, input any) preferences {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/v1/preferences"+route, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var p preferences
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatalf("weather settings %d: %.140s", w.Code, w.Body.String())
		}
		return p
	}
	initial := call("one", "GET", "", nil)
	if initial.WeatherCity != nil || initial.HomeName != "One" || initial.HomeQuote == nil {
		t.Fatal("unexpected first run")
	}
	city := weatherCity{Name: "Cairo", Country: "Egypt", Zone: "Africa/Cairo", Latitude: 30.063, Longitude: 31.25}
	selected := call("one", "POST", "/weather", fields{"city": city})
	if selected.WeatherCity == nil || *selected.WeatherCity != city || selected.TimeZone != "UTC" {
		t.Fatal("city not saved independently")
	}
	if call("two", "GET", "", nil).WeatherCity != nil {
		t.Fatal("cross-member city")
	}
	initial.HomeName = "Another name"
	saved := call("one", "PUT", "", initial)
	if saved.HomeName != "One" || saved.WeatherCity == nil || *saved.WeatherCity != city {
		t.Fatal("stale preferences overwrote city or identity")
	}
	if call("one", "POST", "/weather", fields{"city": nil}).WeatherCity != nil {
		t.Fatal("could not clear city")
	}
}
