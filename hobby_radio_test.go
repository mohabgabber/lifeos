package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLiveRadioMetadata(t *testing.T) {
	const id = "radio-test"
	defer liveTitles.Delete(id)
	res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/mpeg"}, "Icy-Metaint": {"4"}}, Body: io.NopCloser(strings.NewReader("ABCD\x01StreamTitle='A';EFGH\x00IJKL"))}
	if e := tuneRadio(res, id); e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(res.Body)
	if e != nil || string(b) != "ABCDEFGHIJKL" {
		t.Fatalf("%s %v", b, e)
	}
	title, ok := liveTitles.Load(id)
	if !ok || title.(onAir).title != "A" {
		t.Fatal("lost metadata")
	}
	res.Header.Set("Content-Type", "text/html")
	if tuneRadio(res, id) == nil {
		t.Fatal("accepted web page")
	}
}

func TestRadioLanguageCountryFilter(t *testing.T) {
	for _, station := range []radioPick{
		{CountryCode: "eg", Language: "english"}, {Country: "Egypt"}, {Language: "Arabic,English"},
		{LanguageCodes: "eng,ara"}, {LanguageCodes: "ar-EG"}, {Tags: "talk,arabic music"}, {Name: "راديو مصر"},
	} {
		if !excludedStation(station) {
			t.Errorf("did not exclude %+v", station)
		}
	}
	for _, station := range []radioPick{{Country: "Argentina", CountryCode: "AR", Language: "Spanish"}, {Country: "United Arab Emirates", Language: "english"}, {Country: "Portugal", Tags: "rock"}, {Name: "Folk FM"}} {
		if excludedStation(station) {
			t.Errorf("incorrect exclusion %+v", station)
		}
	}
	if !unavailableStation(appItem{Kind: "station", Data: []byte(`{"artist":"Egypt","title":"Pop"}`)}) {
		t.Fatal("legacy saved preset still available")
	}
	if unavailableStation(appItem{Kind: "track", Data: []byte(`{"artist":"Egypt","title":"Pop"}`)}) {
		t.Fatal("music recording hidden")
	}
}
