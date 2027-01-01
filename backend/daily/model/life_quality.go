package model

// Quality describes the source rows behind the same reconciled totals used for
// awards. Missing days are never silently counted as zero or marked as failures.
type QualityEvidence struct {
	Sources         map[string]bool `json:"-"`
	Intervals       []DailySpan     `json:"-"`
	Exact           map[string]bool `json:"-"`
	Repeats         int             `json:"-"`
	Latest, Reading int64           `json:"-"`
}
