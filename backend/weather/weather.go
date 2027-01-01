package weather

import (
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Coordinates come from the city search only. Never send a user's recorded routes.
func CityWeather(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		City  string
		Clear bool
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	item, err := a.Personal("weather-city", "settings")
	if err != nil {
		return nil, err
	}
	var cached struct {
		City string
		At   int64
		Data platform.Fields
	}
	if item.Version > 0 {
		if err = json.Unmarshal(item.Data, &cached); err != nil {
			return nil, err
		}
	}
	if in.Clear {
		if item.Version > 0 {
			err = a.Erase(item.ID, item.Version)
		}
		return platform.Fields{}, err
	}
	city := strings.TrimSpace(in.City)
	if city == "" {
		city = cached.City
	}
	if city == "" {
		return platform.Fields{}, nil
	}
	if len(city) > 100 || len([]rune(city)) < 2 {
		return nil, platform.Bad("Enter a city name")
	}
	if cached.City == city && cached.At > time.Now().Add(-30*time.Minute).Unix() {
		return cached.Data, nil
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	load := func(endpoint string, v any) bool {
		req, err := http.NewRequestWithContext(a.Ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return false
		}
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 100000)).Decode(v) == nil
	}
	unavailable := func() (any, error) {
		if city == cached.City && cached.Data != nil {
			cached.Data["stale"] = true
			return cached.Data, nil
		}
		return nil, platform.Problem{Code: 503, Text: "Weather is temporarily unavailable. Try again later."}
	}
	var places struct {
		Results []struct {
			Name, Country       string
			Latitude, Longitude float64
		}
	}
	if !load("https://geocoding-api.open-meteo.com/v1/search?count=1&language=en&name="+url.QueryEscape(city), &places) {
		return unavailable()
	}
	if len(places.Results) == 0 {
		return nil, platform.Bad("City not found. Check the spelling.")
	}
	loc := places.Results[0]
	decimal := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	var report struct {
		Current struct {
			Temperature *float64 `json:"temperature_2m"`
			Code        int      `json:"weather_code"`
			Day         int      `json:"is_day"`
		}
		Daily struct {
			Min  []float64 `json:"temperature_2m_min"`
			Max  []float64 `json:"temperature_2m_max"`
			Rain []float64 `json:"precipitation_probability_max"`
		}
	}
	if !load("https://api.open-meteo.com/v1/forecast?latitude="+decimal(loc.Latitude)+"&longitude="+decimal(loc.Longitude)+"&timezone=auto&forecast_days=2&current=temperature_2m,weather_code,is_day&daily=temperature_2m_max,temperature_2m_min,precipitation_probability_max", &report) || report.Current.Temperature == nil || len(report.Daily.Max) < 2 || len(report.Daily.Min) < 2 || len(report.Daily.Rain) < 2 {
		return unavailable()
	}
	conditions := "Clear"
	switch c := report.Current.Code; {
	case c >= 95:
		conditions = "Thunderstorms"
	case c >= 85 || c >= 71 && c < 80:
		conditions = "Snow"
	case c >= 51:
		conditions = "Rain"
	case c >= 45:
		conditions = "Fog"
	case c > 0:
		conditions = "Cloudy"
	}
	cached.City = city
	cached.At = time.Now().Unix()
	cached.Data = platform.Fields{"place": loc.Name + ", " + loc.Country, "at": cached.At, "condition": conditions, "day": report.Current.Day == 1, "temp": report.Current.Temperature, "low": report.Daily.Min[1], "high": report.Daily.Max[1], "rain": report.Daily.Rain[1]}
	_, err = a.Save(item, cached)
	return cached.Data, err
}
