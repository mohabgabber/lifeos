package home

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	homemodel "lifeos/backend/home/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	profileservice "lifeos/backend/profile/service"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHomeWeatherPreferences(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 1)}
	api := backend.Handler(&s)
	call := func(actor, method, route string, input any) profileservice.Preferences {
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
		var p profileservice.Preferences
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatalf("weather settings %d: %.140s", w.Code, w.Body.String())
		}
		return p
	}
	initial := call("one", "GET", "", nil)
	if initial.WeatherCity != nil || initial.HomeName != "One" || initial.HomeQuote == nil {
		t.Fatal("unexpected first run")
	}
	city := homemodel.WeatherCity{Name: "Cairo", Country: "Egypt", Zone: "Africa/Cairo", Latitude: 30.063, Longitude: 31.25}
	selected := call("one", "POST", "/weather", platform.Fields{"city": city})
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
	if call("one", "POST", "/weather", platform.Fields{"city": nil}).WeatherCity != nil {
		t.Fatal("could not clear city")
	}
}
