package model

// Only an explicitly selected submission from the current member's synced
// history can be discussed. No client-supplied grade can update a career.
type CareerCoachBrief struct {
	Decision    string `json:"decision"`
	Memo        string `json:"memo"`
	Baseline    string `json:"baseline"`
	Revised     string `json:"revised"`
	Uncertainty string `json:"uncertainty"`
}
