package cinema

import (
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCinemaAutomaticShelves(t *testing.T) {
	files := map[string]cinemamodel.CinemaMeta{
		"pilot":  {Title: "North.S01E01", Kind: "Film"},
		"next":   {Title: "North.S02E01", Kind: "Episode"},
		"bonus":  {Title: "North.S00E03", Kind: "Episode", Season: 1},
		"film":   {Title: "Odyssey", Kind: "Film", Year: 2010},
		"cut":    {Title: "Odyssey - Extended Edition", Kind: "Film", Year: 2010},
		"sequel": {Title: "Odyssey II", Kind: "Film", Year: 2013},
		"clip":   {Title: "Family S01E01", Kind: "Home video"},
	}
	old := []cinemamodel.CinemaCollection{{ID: "1", Name: "North", Items: []string{"pilot", "bonus"}, Manual: true}, {ID: "2", Name: "North S2", Items: []string{"next"}}}
	groups := cinemamodel.MakeShelves(files, old, cinemamodel.CinemaLayout{})
	s := cinemamodel.MediaShelf(groups, "pilot")
	f := cinemamodel.MediaShelf(groups, "film")
	if len(groups) != 3 || s == nil || s.Type != "Series" || s.Slots["bonus"].Season != 0 || s.Slots["next"].Season != 2 || len(s.Items) != 3 || !slices.Equal(old[0].Items, []string{"pilot", "bonus"}) {
		t.Fatal(groups)
	}
	if f == nil || f.Type != "Movie franchise" || f.Slots["cut"].Part != f.Slots["film"].Part || f.Slots["sequel"].Part == f.Slots["film"].Part {
		t.Fatal(groups)
	}
	f.Order = "chronological"
	v := f.Slots["sequel"]
	v.Chronology = 1
	f.Slots["sequel"] = v
	for _, id := range []string{"cut", "film"} {
		v = f.Slots[id]
		v.Chronology = 2
		f.Slots[id] = v
	}
	custom := cinemamodel.MakeShelves(files, old, cinemamodel.CinemaLayout{Groups: []cinemamodel.CinemaShelf{*f}})
	if custom[0].Items[0] != "sequel" || !custom[0].Custom {
		t.Fatal(custom)
	}
	if g := cinemamodel.MediaShelf(groups, "clip"); g == nil || g.Type != "Personal videos" {
		t.Fatal(groups)
	}
}

func TestCinemaCaptionSafety(t *testing.T) {
	v, e := cinemamodel.NormalizeCaptions([]byte("1\r\n00:00:01,500 --> 00:00:02,100\r\n<i>Hello</i> & friends\r\n"), 4)
	if e != nil || !strings.Contains(string(v), "01.500 --> 00:00:02.100\nHello &amp; friends") {
		t.Fatal(string(v), e)
	}
	for _, s := range []string{"not captions", "00:00:02,000 --> 00:00:01,000\nBad", "00:35:00,000 --> 00:35:01,000\nLate"} {
		if _, e := cinemamodel.NormalizeCaptions([]byte(s), 5); e == nil {
			t.Fatal(s)
		}
	}
	for _, u := range []string{"http://127.0.0.1/", "https://subs5.strem.io.evil.example/en/download/subencoding-stremio-utf8/src-api/file/1"} {
		if cinemamodel.CandidateScore(cinemamodel.CinemaCueSource{URL: u}, cinemamodel.CinemaTitle{}, cinemamodel.CinemaQuery{}, cinemamodel.CinemaSlot{}, cinemamodel.CinemaOptions{}) >= 0 {
			t.Fatal("accepted unrelated source")
		}
	}
}

func TestCinemaUndoRegroupingRestoresIndependentSlots(t *testing.T) {
	now := time.Now()
	l := cinemamodel.CinemaLayout{Groups: []cinemamodel.CinemaShelf{{ID: "first", Items: []string{"a", "b"}, Slots: map[string]cinemamodel.CinemaSlot{"a": {Season: 1, Episode: 1, Through: 2}}}}}
	if err := l.RememberGroups(now); err != nil {
		t.Fatal(err)
	}
	l.Groups[0].Items[0] = "c"
	l.Groups[0].Slots["a"] = cinemamodel.CinemaSlot{Episode: 5}
	if err := l.UndoGroups(now); err != nil {
		t.Fatal(err)
	}
	if l.Groups[0].Items[0] != "a" || l.Groups[0].Slots["a"].Through != 2 {
		t.Fatal("regrouping lost earlier order")
	}
	if l.UndoGroups(now) == nil {
		t.Fatal("snapshot may only be restored once")
	}
	if err := l.RememberGroups(now); err != nil {
		t.Fatal(err)
	}
	if l.UndoGroups(now.Add(25*time.Hour)) == nil {
		t.Fatal("expired grouping restored")
	}
}

func TestCinemaCaptionEditIsIndependentOfPlaybackAndOtherCuts(t *testing.T) {
	now := time.Now()
	x := cinemamodel.CinemaTitle{Purpose: "video", State: "ready", Metadata: cinemamodel.CinemaMeta{Captions: []string{"one", "two"}}, Progress: cinemamodel.CinemaProgress{Position: 720, Duration: 920, Favorite: true, CaptionCut: "cut-one", CaptionEdited: 1, Timing: map[string]cinemamodel.CinemaAlignment{"two": {Offset: 2}}}}
	edit := cinemamodel.CinemaProgress{Caption: "one", CaptionCut: "cut-one", CaptionEdited: 2, Timing: map[string]cinemamodel.CinemaAlignment{"one": {Offset: -1.25}}}
	p, err := cinemamodel.MergeCinemaCaption(x, edit, now)
	if err != nil || p.Position != 720 || !p.Favorite || p.Timing["one"].Offset != -1.25 || p.Timing["two"].Offset != 2 {
		t.Fatalf("unrelated progress changed: %v %v", p, err)
	}
	x.Progress = p
	edit.Caption = "off"
	edit.CaptionEdited = 1
	if state, _ := cinemamodel.MergeCinemaCaption(x, edit, now); state.Caption != "one" {
		t.Fatal("stale device overrode a later choice")
	}
	edit.CaptionEdited = 3
	if state, err := cinemamodel.MergeCinemaCaption(x, edit, now); err != nil || state.Caption != "off" {
		t.Fatal("explicit Off ignored")
	}
	edit.CaptionCut = "cut-two"
	if _, err := cinemamodel.MergeCinemaCaption(x, edit, now); err == nil {
		t.Fatal("accepted timing from a different cut")
	}
	edit.CaptionCut = "cut-one"
	edit.Timing["unrelated"] = cinemamodel.CinemaAlignment{Offset: 3}
	if _, err := cinemamodel.MergeCinemaCaption(x, edit, now); err == nil {
		t.Fatal("unknown track accepted")
	}
}

func TestCinemaLookupProtectionDoesNotDependOnDisplayOrShelfOrder(t *testing.T) {
	a := cinemamodel.CinemaActor{Age: 18}
	x := cinemamodel.CinemaTitle{ID: "one", Metadata: cinemamodel.CinemaMeta{Kind: "Film"}}
	layout := cinemamodel.CinemaLayout{Groups: []cinemamodel.CinemaShelf{{Items: []string{"one"}, Type: "Films"}}}
	if !cinemamodel.CinemaLookupEligible(a, x, layout) {
		t.Fatal("regular movie excluded")
	}
	for _, restricted := range []cinemamodel.CinemaActor{{Age: 17}, {Age: 18, Proof: "concealed"}, {Age: 18, Member: platform.Member{Restricted: true}}} {
		if cinemamodel.CinemaLookupEligible(restricted, x, layout) {
			t.Fatal("profile must not perform lookup")
		}
	}
	personal := x
	personal.Metadata.Kind = "Home video"
	if cinemamodel.CinemaLookupEligible(a, personal, layout) {
		t.Fatal("manual film shelf cannot enable lookup")
	}
	layout.Options.Original = true
	layout.Groups = append(layout.Groups, cinemamodel.CinemaShelf{Items: []string{"one"}, Type: "Personal videos"})
	if cinemamodel.CinemaLookupEligible(a, x, layout) {
		t.Fatal("personal shelf was ignored")
	}
}
