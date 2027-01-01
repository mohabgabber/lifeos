package games

import (
	"io"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"strings"
	"testing"
)

func TestLiveRadioMetadata(t *testing.T) {
	const id = "radio-test"
	defer musicmodel.LiveTitles.Delete(id)
	res := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"audio/mpeg"}, "Icy-Metaint": {"4"}}, Body: io.NopCloser(strings.NewReader("ABCD\x01StreamTitle='A';EFGH\x00IJKL"))}
	if e := musicmodel.TuneRadio(res, id); e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(res.Body)
	if e != nil || string(b) != "ABCDEFGHIJKL" {
		t.Fatalf("%s %v", b, e)
	}
	title, ok := musicmodel.LiveTitles.Load(id)
	if !ok || title.(musicmodel.OnAir).Title != "A" {
		t.Fatal("lost metadata")
	}
	res.Header.Set("Content-Type", "text/html")
	if musicmodel.TuneRadio(res, id) == nil {
		t.Fatal("accepted web page")
	}
}

func TestRadioLanguageCountryFilter(t *testing.T) {
	for _, station := range []musicmodel.RadioPick{
		{CountryCode: "eg", Language: "english"}, {Country: "Egypt"}, {Language: "Arabic,English"},
		{LanguageCodes: "eng,ara"}, {LanguageCodes: "ar-EG"}, {Tags: "talk,arabic music"}, {Name: "راديو مصر"},
	} {
		if !musicmodel.ExcludedStation(station) {
			t.Errorf("did not exclude %+v", station)
		}
	}
	for _, station := range []musicmodel.RadioPick{{Country: "Argentina", CountryCode: "AR", Language: "Spanish"}, {Country: "United Arab Emirates", Language: "english"}, {Country: "Portugal", Tags: "rock"}, {Name: "Folk FM"}} {
		if musicmodel.ExcludedStation(station) {
			t.Errorf("incorrect exclusion %+v", station)
		}
	}
	if !musicmodel.UnavailableStation(platform.AppItem{Kind: "station", Data: []byte(`{"artist":"Egypt","title":"Pop"}`)}) {
		t.Fatal("legacy saved preset still available")
	}
	if musicmodel.UnavailableStation(platform.AppItem{Kind: "track", Data: []byte(`{"artist":"Egypt","title":"Pop"}`)}) {
		t.Fatal("music recording hidden")
	}
}
