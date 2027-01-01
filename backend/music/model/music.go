package model

type MusicNote struct {
	ID   string  `json:"id,omitempty"`
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

type Recording struct {
	RadioLanguage string `json:"radioLanguage,omitempty"`
	MusicTags
	Description string      `json:"description,omitempty"`
	Summary     string      `json:"summary,omitempty"`
	Transcript  []MusicNote `json:"transcript,omitempty"`
	Chapters    []MusicNote `json:"chapters,omitempty"`
	Published   string      `json:"published,omitempty"`
	Source      string      `json:"source,omitempty"`
	Edited      bool        `json:"edited,omitempty"`
	Peaks       []int       `json:"peaks,omitempty"`
}

type MusicPosition struct {
	Position         float64     `json:"position"`
	Duration         float64     `json:"duration"`
	Favorite         bool        `json:"favorite"`
	Rating           int         `json:"rating"`
	Count            int         `json:"count"`
	PlayedAt         string      `json:"playedAt,omitempty"`
	Played           bool        `json:"played"`
	Archived         bool        `json:"archived"`
	Retain           bool        `json:"retain"`
	Bookmarks        []MusicNote `json:"bookmarks,omitempty"`
	DeletedBookmarks []string    `json:"deletedBookmarks,omitempty"`
}

type MusicConditions struct {
	Genre  string `json:"genre,omitempty"`
	Rating int    `json:"rating,omitempty"`
	Year   int    `json:"year,omitempty"`
	Days   int    `json:"days,omitempty"`
}

type MusicMix struct {
	Conditions *MusicConditions `json:"conditions,omitempty"`
	Name       string           `json:"name"`
	IDs        []string         `json:"ids"`
	Rule       string           `json:"rule,omitempty"`
	Match      string           `json:"match,omitempty"`
}

type MusicQueue struct {
	Entries []string `json:"entries,omitempty"`

	IDs      []string `json:"ids"`
	Index    int      `json:"index"`
	Position float64  `json:"position"`
	Repeat   string   `json:"repeat"`
	Shuffle  bool     `json:"shuffle"`
}

type podcastOptions struct {
	SkipSilence bool `json:"skipSilence"`
	Enhance     bool `json:"enhance"`
	Normalize   bool `json:"normalize"`
	NoRewind    bool `json:"noRewind"`
}

type MusicOptions struct {
	Podcasts    map[string]podcastOptions `json:"podcasts,omitempty"`
	NoRewind    bool                      `json:"noRewind"`
	ShowSpeeds  map[string]float64        `json:"showSpeeds,omitempty"`
	Wifi        string                    `json:"wifi"`
	Mobile      string                    `json:"mobile"`
	Download    string                    `json:"download"`
	WifiOnly    bool                      `json:"wifiOnly"`
	OfflineMB   int                       `json:"offlineMB"`
	History     bool                      `json:"history"`
	LockScreen  bool                      `json:"lockScreen"`
	Normalize   bool                      `json:"normalize"`
	Crossfade   int                       `json:"crossfade"`
	Back        int                       `json:"back"`
	Forward     int                       `json:"forward"`
	SkipSilence bool                      `json:"skipSilence"`
	Enhance     bool                      `json:"enhance"`
}

var MusicProfiles = []string{"64", "128", "256", "320"}
