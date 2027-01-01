package cinema

import (
	"context"
	cinemamodel "lifeos/backend/cinema/model"
	"strings"
	"testing"
)

func TestCinemaQuery(t *testing.T) {
	cases := []struct {
		m        cinemamodel.CinemaMeta
		group    string
		expected cinemamodel.CinemaQuery
	}{
		{cinemamodel.CinemaMeta{Title: "Night.Flight.2019.1080p.WEB-DL.x264", Kind: "Film"}, "", cinemamodel.CinemaQuery{Kind: "movie", Name: "Night Flight", Region: "", Year: 2019}},
		{cinemamodel.CinemaMeta{Title: "House of Cards (US) - S01E07 - Chapter 7", Kind: "Episode"}, "Series", cinemamodel.CinemaQuery{Kind: "series", Name: "House of Cards", Region: "united states", Year: 0}},
		{cinemamodel.CinemaMeta{Title: "S02E10", Kind: "Episode"}, "Show.Name.S02.720p", cinemamodel.CinemaQuery{Kind: "series", Name: "Show Name", Region: "", Year: 0}},
		{cinemamodel.CinemaMeta{Title: "Pilot", Kind: "Episode", Series: "The Office (UK)"}, "Drama", cinemamodel.CinemaQuery{Kind: "series", Name: "The Office", Region: "united kingdom", Year: 0}},
		{cinemamodel.CinemaMeta{Title: "1917", Year: 1917, Kind: "Film"}, "", cinemamodel.CinemaQuery{Kind: "movie", Name: "1917", Region: "", Year: 0}},
		{cinemamodel.CinemaMeta{Title: "Some series 1x02", Kind: "Film"}, "", cinemamodel.CinemaQuery{Kind: "series", Name: "Some series", Region: "", Year: 0}},
		{cinemamodel.CinemaMeta{Title: "Untitled.2019.1080p", Kind: "Film"}, "", cinemamodel.CinemaQuery{}},
		{cinemamodel.CinemaMeta{Title: "VID_20201110_181237", Kind: "Film"}, "", cinemamodel.CinemaQuery{}},
		{cinemamodel.CinemaMeta{Title: "https://example.org/private?name", Kind: "Film"}, "", cinemamodel.CinemaQuery{}},
		{cinemamodel.CinemaMeta{Title: "Snow", Kind: "Home video"}, "", cinemamodel.CinemaQuery{}},
		{cinemamodel.CinemaMeta{Title: "Pilot", Kind: "Episode"}, "", cinemamodel.CinemaQuery{}},
	}
	for _, tc := range cases {
		if got := cinemamodel.ParseCinemaQuery(tc.m, tc.group); got != tc.expected {
			t.Errorf("%s got %+v want %+v", tc.m.Title, got, tc.expected)
		}
	}
}

func TestCinemaCatalogAmbiguity(t *testing.T) {
	calls := 0
	read := func(ctx context.Context, raw string, limit int64) ([]byte, error) {
		calls++
		switch {
		case strings.Contains(raw, "/catalog/series/"):
			return []byte(`{"metas":[{"id":"tt1000001","name":"North","type":"series","releaseInfo":"2001"},{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005"},{"id":"tt1000003","name":"Northwest","type":"series","releaseInfo":"2005"},{"id":"../../other","name":"North","type":"series","releaseInfo":"2005"}]}`), nil
		case strings.Contains(raw, "/meta/series/tt1000001.json"):
			return []byte(`{"meta":{"id":"tt1000001","name":"North","type":"series","releaseInfo":"2001–2004","description":"Older","country":"United Kingdom"}}`), nil
		case strings.Contains(raw, "/meta/series/tt1000002.json"):
			return []byte(`{"meta":{"id":"tt1000002","name":"North","type":"series","releaseInfo":"2005–2007","description":"Newer","country":"United States"}}`), nil
		case strings.Contains(raw, "/poster/medium/tt1000002/"):
			return []byte("invalid image"), nil
		default:
			t.Errorf("unexpected endpoint %v", raw)
			return nil, cinemamodel.CatalogDown
		}
	}
	q := cinemamodel.CinemaQuery{Kind: "series", Name: "North"}
	if got, err := fetchCatalog(t.Context(), q, read); err != nil || got.Description != "" || calls != 1 {
		t.Fatal("auto-selected a remake without evidence")
	}
	q.Region = "united states"
	if got, err := fetchCatalog(t.Context(), q, read); err == nil || got.Description != "Newer" || got.Image != nil {
		t.Fatal("lost valid summary on corrupt poster")
	}
	q.Year = 2005
	q.Region = ""
	calls = 0
	if got, _ := fetchCatalog(t.Context(), q, read); got.Description != "Newer" || calls != 3 {
		t.Fatal("did not filter remakes by release year")
	}
}
