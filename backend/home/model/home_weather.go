package model

import (
	"context"
	"encoding/json"
	"golang.org/x/sync/singleflight"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type WeatherCity struct {
	Name      string  `json:"name"`
	Country   string  `json:"country"`
	Region    string  `json:"admin1,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Zone      string  `json:"timezone"`
}

func (c WeatherCity) Valid() bool {
	if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Country) == "" || c.Latitude < -90 || c.Latitude > 90 || c.Longitude < -180 || c.Longitude > 180 || len(c.Name)+len(c.Region)+len(c.Country) > 440 || len(c.Zone) > 80 || !strings.Contains(c.Zone, "/") || strings.IndexFunc(c.Name+c.Country+c.Region, unicode.IsControl) >= 0 {
		return false
	}
	_, err := time.LoadLocation(c.Zone)
	return err == nil
}

type HomeQuote struct {
	Text   string `json:"text"`
	Author string `json:"author"`
	Source string `json:"source"`
}

// Retain the edition on each excerpt for attribution in Home.
var Reflections = []HomeQuote{
	{"One must still have chaos in one, to give birth to a dancing star.", "Friedrich Nietzsche", "Thus Spake Zarathustra, Prologue §5 · Thomas Common"},
	{"Learning without thought is labour lost; thought without learning is perilous.", "Confucius", "Analects II.15 · James Legge"},
	{"Hatred ceases by love", "Buddha", "Dhammapada, verse 5 · Max Müller"},
	{"One must imagine Sisyphus happy.", "Albert Camus", "The Myth of Sisyphus · Justin O’Brien"},
	{"The important thing is not to stop questioning.", "Albert Einstein", "Interview with William Miller · LIFE, May 2, 1955"},
	{"He will win who knows when to fight and when not to fight.", "Sun Tzu", "The Art of War, III · Lionel Giles"},
	{"Within is the fountain of all good.", "Marcus Aurelius", "Meditations · Meric Casaubon"},
}

var conditionsClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var weatherFlights singleflight.Group

// s.limit uses ten-minute windows. Even back-to-back windows keep this
// household below the Open-Meteo non-commercial daily allowance.
const weatherCallsPerWindow = 60

var conditionsStore = struct {
	sync.Mutex
	entries map[string]cachedConditions
}{entries: make(map[string]cachedConditions)}

type cachedConditions struct {
	until time.Time
	data  platform.Fields
}

func meteoFetch(ctx context.Context, endpoint string, query url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "LifeOS-Home/1.0")
	res, err := conditionsClient.Do(req)
	unavailable := platform.Problem{Code: 503, Text: "Weather service is unavailable. Please try again."}
	if err != nil {
		return unavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(out) != nil {
		return unavailable
	}
	return nil
}

func findCities(ctx context.Context, query string) (platform.Fields, error) {
	var response struct {
		Results []struct {
			WeatherCity
			Code string `json:"feature_code"`
		}
	}
	err := meteoFetch(ctx, "https://geocoding-api.open-meteo.com/v1/search", url.Values{"count": {"30"}, "name": {query}, "language": {"en"}}, &response)
	if err != nil {
		return nil, err
	}
	cities := []WeatherCity{}
	for _, row := range response.Results {
		if strings.HasPrefix(row.Code, "PPL") && row.Valid() {
			cities = append(cities, row.WeatherCity)
		}
		if len(cities) >= 12 {
			break
		}
	}
	return platform.Fields{"cities": cities}, nil
}

func HomeWeather(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Query string       `json:"query"`
		City  *WeatherCity `json:"city"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	actor, err := platform.SessionMember(ctx, tx, r)
	tx.Rollback()
	if err != nil {
		return nil, err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if in.City == nil {
		term := strings.TrimSpace(in.Query)
		if len([]rune(term)) < 2 || len(term) > 200 || strings.IndexFunc(term, unicode.IsControl) >= 0 {
			return nil, platform.Bad("Enter a city or city and country")
		}
		if err = s.Limit(ctx, "cities:"+actor.ID, 30); err != nil {
			return nil, err
		}
		if err = s.Limit(ctx, "home-weather-provider", weatherCallsPerWindow); err != nil {
			return nil, err
		}
		return findCities(ctx, term)
	}
	c := *in.City
	if !c.Valid() {
		return nil, platform.Bad("Choose a city from the results")
	}
	// Send only the rounded city centre. No member, device or GPS identifiers.
	lat, lon := strconv.FormatFloat(c.Latitude, 'f', 3, 64), strconv.FormatFloat(c.Longitude, 'f', 3, 64)
	key := lat + "," + lon
	return weatherFlightsResult(ctx, s, actor.ID, key, lat, lon)
}

func weatherFlightsResult(ctx context.Context, s *platform.Server, actorID, key, lat, lon string) (any, error) {
	result, err, _ := weatherFlights.Do(key, func() (any, error) {
		conditionsStore.Lock()
		old := conditionsStore.entries[key]
		conditionsStore.Unlock()
		if time.Now().Before(old.until) {
			return old.data, nil
		}
		if err := s.Limit(ctx, "weather:"+actorID, 30); err != nil {
			return nil, err
		}
		if err := s.Limit(ctx, "home-weather-provider", weatherCallsPerWindow); err != nil {
			return nil, err
		}
		var result struct {
			Current struct {
				Temp *float64 `json:"temperature_2m"`
				Code *int     `json:"weather_code"`
				Day  int      `json:"is_day"`
			}
		}
		err := meteoFetch(ctx, "https://api.open-meteo.com/v1/forecast", url.Values{
			"latitude": {lat}, "longitude": {lon}, "timezone": {"auto"}, "current": {"temperature_2m,weather_code,is_day"},
		}, &result)
		if err != nil {
			return nil, err
		}
		now := result.Current
		if now.Temp == nil || now.Code == nil {
			return nil, platform.Problem{Code: 503, Text: "Current weather is unavailable"}
		}
		data := platform.Fields{"temperature": *now.Temp, "code": *now.Code, "day": now.Day == 1}
		conditionsStore.Lock()
		if len(conditionsStore.entries) >= 512 {
			clear(conditionsStore.entries)
		}
		conditionsStore.entries[key] = cachedConditions{time.Now().Add(15 * time.Minute), data}
		conditionsStore.Unlock()
		return data, nil
	})
	return result, err
}
