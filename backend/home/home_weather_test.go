package home

import (
	homemodel "lifeos/backend/home/model"
	homeservice "lifeos/backend/home/service"
	profileservice "lifeos/backend/profile/service"
	"testing"
	"time"
)

func TestHomeWeatherLocation(t *testing.T) {
	city := homemodel.WeatherCity{Name: "Cairo", Country: "Egypt", Zone: "Africa/Cairo", Latitude: 30.063, Longitude: 31.25}
	if !city.Valid() {
		t.Fatal("valid city rejected")
	}
	broken := city
	broken.Zone = "Mars/City"
	if broken.Valid() {
		t.Fatal("unknown zone accepted")
	}
	broken = city
	broken.Longitude = -181
	if broken.Valid() {
		t.Fatal("invalid location accepted")
	}
	now := time.Date(2025, 1, 12, 22, 5, 0, 0, time.UTC)
	prefs := profileservice.Preferences{WeatherCity: &city, TimeZone: "UTC"}
	if homeservice.QuoteForDay("one", prefs, now) != homeservice.QuoteForDay("one", prefs, now.Add(8*time.Hour)) {
		t.Fatal("quote changed within a local day")
	}
}
