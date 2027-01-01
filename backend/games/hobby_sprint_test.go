package games

import (
	"reflect"
	"strconv"
	"testing"
)

func TestSprintChallenges(t *testing.T) {
	for _, game := range []string{"Arithmetic", "Percentages", "Common factors", "Remainders", "Square sprint", "Parity", "Pattern lock"} {
		for turn := 0; turn < 100; turn++ {
			quiz, ok := sprintChallenge(game, "same seed", turn)
			same, _ := sprintChallenge(game, "same seed", turn)
			if !ok || quiz.prompt == "" || quiz.answer < 0 || quiz.answer >= len(quiz.choices) || !reflect.DeepEqual(quiz, same) {
				t.Fatalf("%s inconsistent challenge %+v", game, quiz)
			}
			seen := map[string]bool{}
			for _, s := range quiz.choices {
				if seen[s] || s == "" {
					t.Fatalf("%s invalid options %+v", game, quiz)
				}
				seen[s] = true
			}
			if game == "Parity" {
				x, _ := strconv.Atoi(quiz.prompt)
				if x%2 != quiz.answer {
					t.Fatalf("bad parity %+v", quiz)
				}
			}
		}
	}
	if _, ok := sprintChallenge("Gibberish", "seed", 0); ok {
		t.Fatal("unknown race accepted")
	}
}
