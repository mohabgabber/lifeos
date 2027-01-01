package model

import (
	"slices"
)

// A limit ticket cannot request a course, a card by ID or a review history.
// Both read and grade recheck the current intervention and the same due card.
type pauseReview struct {
	Key   string `json:"key,omitempty"`
	Grade string `json:"grade,omitempty"`
}

func EligiblePause(groups []LimitView, group string) bool {
	return slices.ContainsFunc(groups, func(g LimitView) bool {
		return g.ID == group && g.Intervention == "Academy" && g.Blocked == "" && g.Remaining > 0
	})
}
