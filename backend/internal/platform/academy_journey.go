package platform

type StudyAward struct {
	Event   string `json:"event,omitempty"`
	XP      int    `json:"xp"`
	Level   int    `json:"level"`
	Title   string `json:"title"`
	Major   bool   `json:"major"`
	Sound   bool   `json:"sound"`
	Haptics bool   `json:"haptics"`
	Motion  bool   `json:"motion"`
}
