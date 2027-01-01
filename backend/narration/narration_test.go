package narration

import (
	"strings"
	"testing"
)

func TestListenRequestValidation(t *testing.T) {
	for _, app := range []string{"home", "hobbies", "learning", "careers"} {
		for _, voice := range []string{"af_heart", "bm_george", "ljspeech"} {
			in := ListenInput{App: app, Text: strings.Repeat("é", 320), Voice: voice}
			if !in.Valid() {
				t.Fatalf("Valid request rejected for %s, %s", app, voice)
			}
			in.Text += "x"
			if in.Valid() {
				t.Fatal("oversized passage accepted")
			}
		}
	}
	for _, in := range []ListenInput{
		{App: "learning", Text: "\n ", Voice: "af_heart"},
		{App: "learning", Text: "one", Voice: "other"},
		{App: "learning", Text: "one", Voice: "bm_george", Source: strings.Repeat("s", 129)},
		{App: "unknown", Text: "one", Voice: "bm_george"},
	} {
		if in.Valid() {
			t.Errorf("invalid request accepted: %+v", in)
		}
	}
}
