package academy

import (
	academymodel "lifeos/backend/academy/model"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"math/rand"
	"testing"
)

func TestStudyPathSources(t *testing.T) {
	p := academymodel.AcademyPath{Title: "Portfolio lab", Steps: []academymodel.AcademyStep{{Area: "Courses", Title: "Math", Course: "a-1"}, {Area: "Project", Title: "Apply learning"}}}
	if !p.Valid() {
		t.Fatal("valid sequence was rejected")
	}
	p.Steps[1].Course = "abc"
	if p.Valid() {
		t.Fatal("unexpected course on project")
	}
	p.Steps[1] = academymodel.AcademyStep{Title: "Record", Area: "finance"}
	if p.Valid() {
		t.Fatal("unsupported area accepted")
	}
}

func TestCinemaEnergyAlignment(t *testing.T) {
	noise := make([]byte, 1800)
	if _, ok := cinemamodel.CaptionShift(noise, 0, nil); ok {
		t.Fatal("silence generated an alignment")
	}
	var cues [][2]int
	rng := rand.New(rand.NewSource(204))
	for i := 135; i < 1550; i += 21 + rng.Intn(55) {
		length := 12 + rng.Intn(10)
		cues = append(cues, [2]int{i, i + length})
		for j := i + 15; j < i+length+15; j++ {
			noise[j] = 100
		}
	}
	offset, ok := cinemamodel.CaptionShift(noise, 0, cues)
	if !ok || offset != 1.5 {
		t.Fatalf("alignment = %v, %v", offset, ok)
	}
}

func TestCinemaSharedSegments(t *testing.T) {
	a := make([]byte, 800)
	b := make([]byte, 800)
	if _, end := cinemamodel.RepeatedSegment(a, b, 10); end != 0 {
		t.Fatal("matched silence")
	}
	rng := rand.New(rand.NewSource(411))
	for i := 100; i < 500; i++ {
		a[i] = byte(rng.Intn(180))
	}
	copy(b[240:], a[100:500])
	start, end := cinemamodel.RepeatedSegment(a, b, 10)
	if start != 10 || end != 50 {
		t.Fatalf("interval %d to %d", start, end)
	}
}

func TestAcademyEvidenceScope(t *testing.T) {
	for _, link := range []academymodel.LearningReference{
		{App: "research", Kind: "Paper", ID: "study-7", Archive: "march", Relation: "Contradicts"},
		{App: "learning", Kind: "lesson", ID: "unit7", Relation: "Definition"},
		{App: "learning", Kind: "flashcards", ID: "course4", Relation: "Related"},
	} {
		if !link.Valid() {
			t.Fatal("reference should be valid", link)
		}
		link.App = "finance"
		if link.Valid() {
			t.Fatal("unrelated app reference accepted")
		}
	}
	if (&academymodel.LearningReference{App: "research", ID: "paper", Relation: "Supports", Kind: "Paper"}).Valid() {
		t.Fatal("paper without an archive accepted")
	}
	if (&academymodel.LearningReference{App: "learning", ID: "../file", Relation: "Related", Kind: "lesson"}).Valid() {
		t.Fatal("path-like ID accepted")
	}
	var none *academymodel.LearningReference
	if !none.Valid() {
		t.Fatal("old notes should remain valid")
	}
}

func TestMixedExamValidation(t *testing.T) {
	for _, ids := range [][]string{{"one"}, {"one", "one"}, make([]string, 13)} {
		if _, err := assembleLearnExam(platform.AppRequest{}, academymodel.LearnInput{Name: "Practice", Sources: ids}); err == nil {
			t.Fatal("bad bank selection accepted")
		}
	}
}
