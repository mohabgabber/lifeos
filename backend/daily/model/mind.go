package model

import (
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

type MindInput struct {
	Receipt     string                `json:"receipt,omitempty"`
	Merge       string                `json:"merge,omitempty"`
	Client      string                `json:"-"`
	Mode        string                `json:"mode"`
	Activity    string                `json:"activity"`
	Link        string                `json:"link"`
	Block       string                `json:"block"`
	Assign      bool                  `json:"assign"`
	Segment     string                `json:"segment"`
	Start       int64                 `json:"start"`
	End         int64                 `json:"end"`
	Split       int64                 `json:"split"`
	Minutes     int                   `json:"minutes"`
	Offline     []OfflineClockCommand `json:"offline"`
	Voice       []byte                `json:"voice"`
	RemoveVoice bool                  `json:"removeVoice"`
	Command     string                `json:"command"`
	Version     int                   `json:"version"`
	Plan        FocusPlan             `json:"plan"`
	Listen      bool                  `json:"listen"`
	Confirm     bool                  `json:"confirm"`
	ID          string                `json:"id"`
	Cursor      string                `json:"cursor"`
	Entry       MindRecord            `json:"entry"`
}

type MindRecord struct {
	Prompt       string     `json:"prompt,omitempty"`
	VoiceSeconds int        `json:"voiceSeconds,omitempty"`
	Kind         string     `json:"kind"`
	At           int64      `json:"at"`
	Name         string     `json:"name"`
	Text         string     `json:"text,omitempty"`
	Mood         int        `json:"mood,omitempty"`
	Stress       int        `json:"stress,omitempty"`
	Sleep        *float64   `json:"sleep,omitempty"`
	Gains        []int      `json:"gains,omitempty"`
	Fade         int        `json:"fade,omitempty"`
	Minutes      int        `json:"minutes,omitempty"`
	Plan         *FocusPlan `json:"plan,omitempty"`
}

func MindKinds(app string) []string {
	if app == platform.MindJournal {
		return []string{"Journal", "Gratitude", "Reflection", "Worry", "Morning intention", "Evening reflection", "Achievement", "Prompt"}
	}
	return []string{"Mood", "Meditation", "Mix", "Preset"}
}

func (r *MindRecord) Validate(app string) error {
	r.Name = strings.TrimSpace(r.Name)
	if !slices.Contains(MindKinds(app), r.Kind) || len(r.Name) > 240 || r.At <= 0 || r.At > time.Now().Add(24*time.Hour).UnixMilli() {
		return platform.Bad("Check the entry type, date and name")
	}
	if app == platform.MindJournal {
		r.Text = strings.TrimSpace(r.Text)
		r.Prompt = strings.TrimSpace(r.Prompt)
		if len(r.Prompt) > 2000 || (r.Kind == "Prompt" && (len(r.Text) > 2000 || r.VoiceSeconds != 0 || r.Prompt != "")) {
			return platform.Bad("Use a short written prompt")
		}
		if r.Text == "" && r.VoiceSeconds == 0 || len(r.Text) > 40000 {
			return platform.Bad("Add a recording or write an entry up to 40,000 bytes")
		}
		*r = MindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Text: r.Text, VoiceSeconds: r.VoiceSeconds, Prompt: r.Prompt}
		return nil
	}
	if r.Text != "" || r.Prompt != "" {
		return platform.Bad("Use the private journal for writing")
	}
	switch r.Kind {
	case "Mood":
		if r.Mood < 1 || r.Mood > 5 || r.Stress < 1 || r.Stress > 5 || (r.Sleep != nil && (*r.Sleep < 0 || *r.Sleep > 24)) {
			return platform.Bad("Check the mood, stress and sleep values")
		}
		*r = MindRecord{Kind: r.Kind, At: r.At, Mood: r.Mood, Stress: r.Stress, Sleep: r.Sleep}
	case "Preset":
		if r.Plan == nil || !r.Plan.Valid() || r.Name == "" {
			return platform.Bad("Name this preset and check the intervals")
		}
		*r = MindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Plan: r.Plan}
	case "Meditation":
		if r.Minutes < 1 || r.Minutes > 120 || !slices.Contains([]string{"Guided", "Silent", "Even breathing", "Box breathing", "Morning", "Evening", "Sleep", "Mindfulness", "Letting go"}, r.Name) {
			return platform.Bad("Choose a supported meditation")
		}
		*r = MindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Minutes: r.Minutes}
	case "Mix":
		if r.Name == "" || len(r.Gains) != 7 || r.Minutes < 0 || r.Minutes > 720 || r.Fade < 0 || r.Fade > 30 {
			return platform.Bad("Name the mix and check the sleep and fade times")
		}
		for _, v := range r.Gains {
			if v < 0 || v > 100 {
				return platform.Bad("Check the mix levels")
			}
		}
		*r = MindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Gains: r.Gains, Minutes: r.Minutes, Fade: r.Fade}
	}
	return nil
}
