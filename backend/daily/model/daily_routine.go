package model

// The legacy list of step names remains readable on older clients. Timing and
// shortcuts are explicit per step and never inferred from the name.
type DailyStep struct {
	Advance  bool   `json:"advance,omitempty"`
	Profile  string `json:"profile,omitempty"`
	Revision int    `json:"revision,omitempty"`
	Action   string `json:"action"`
	Seconds  int    `json:"seconds"`
	Optional bool   `json:"optional"`
}

type DailyRun struct {
	FocusKey string `json:"focusKey,omitempty"`
	Entered  int64  `json:"entered,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Index    int    `json:"index"`
	Due      int64  `json:"due"`
	Left     int64  `json:"left"`
	Paused   bool   `json:"paused"`
	Skipped  []int  `json:"skipped,omitempty"`
}
