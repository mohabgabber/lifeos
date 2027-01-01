package academy

import (
	academymodel "lifeos/backend/academy/model"
	"testing"
)

func TestStudyLocatorBoundary(t *testing.T) {
	for _, loc := range []academymodel.StudyLocator{{App: "research", ID: "x", Document: "paper", Anchor: "intro"}} {
		if !loc.Valid() {
			t.Fatalf("valid locator rejected %+v", loc)
		}
	}
	for _, loc := range []academymodel.StudyLocator{{App: "books", ID: "x", Offset: 2}, {App: "newsroom", ID: "x", Document: "file"}, {App: "research", ID: "x"}, {App: "finance", ID: "x"}, {App: "books", ID: "../x"}} {
		if loc.Valid() {
			t.Fatalf("invalid locator accepted %+v", loc)
		}
	}
}
