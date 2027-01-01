package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

const mindJournal = "mind-journal"

type mindInput struct {
	Receipt     string `json:"receipt,omitempty"`
	Merge       string `json:"merge,omitempty"`
	client      string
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
	Offline     []offlineClockCommand `json:"offline"`
	Voice       []byte                `json:"voice"`
	RemoveVoice bool                  `json:"removeVoice"`
	Command     string                `json:"command"`
	Version     int                   `json:"version"`
	Plan        focusPlan             `json:"plan"`
	Listen      bool                  `json:"listen"`
	Confirm     bool                  `json:"confirm"`
	ID          string                `json:"id"`
	Cursor      string                `json:"cursor"`
	Entry       mindRecord            `json:"entry"`
}
type mindRecord struct {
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
	Plan         *focusPlan `json:"plan,omitempty"`
}

func (s *server) mindRoutes(register func(string, endpoint)) {
	s.registerApp(register, "mind", strings.Fields("timer list save erase"), mindAPI)
	s.registerApp(register, mindJournal, strings.Fields("list save erase voice"), mindAPI)
}

func mindKinds(app string) []string {
	if app == mindJournal {
		return []string{"Journal", "Gratitude", "Reflection", "Worry", "Morning intention", "Evening reflection", "Achievement", "Prompt"}
	}
	return []string{"Mood", "Meditation", "Mix", "Preset"}
}
func (r *mindRecord) validate(app string) error {
	r.Name = strings.TrimSpace(r.Name)
	if !slices.Contains(mindKinds(app), r.Kind) || len(r.Name) > 240 || r.At <= 0 || r.At > time.Now().Add(24*time.Hour).UnixMilli() {
		return bad("Check the entry type, date and name")
	}
	if app == mindJournal {
		r.Text = strings.TrimSpace(r.Text)
		r.Prompt = strings.TrimSpace(r.Prompt)
		if len(r.Prompt) > 2000 || (r.Kind == "Prompt" && (len(r.Text) > 2000 || r.VoiceSeconds != 0 || r.Prompt != "")) {
			return bad("Use a short written prompt")
		}
		if r.Text == "" && r.VoiceSeconds == 0 || len(r.Text) > 40000 {
			return bad("Add a recording or write an entry up to 40,000 bytes")
		}
		*r = mindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Text: r.Text, VoiceSeconds: r.VoiceSeconds, Prompt: r.Prompt}
		return nil
	}
	if r.Text != "" || r.Prompt != "" {
		return bad("Use the private journal for writing")
	}
	switch r.Kind {
	case "Mood":
		if r.Mood < 1 || r.Mood > 5 || r.Stress < 1 || r.Stress > 5 || (r.Sleep != nil && (*r.Sleep < 0 || *r.Sleep > 24)) {
			return bad("Check the mood, stress and sleep values")
		}
		*r = mindRecord{Kind: r.Kind, At: r.At, Mood: r.Mood, Stress: r.Stress, Sleep: r.Sleep}
	case "Preset":
		if r.Plan == nil || !r.Plan.valid() || r.Name == "" {
			return bad("Name this preset and check the intervals")
		}
		*r = mindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Plan: r.Plan}
	case "Meditation":
		if r.Minutes < 1 || r.Minutes > 120 || !slices.Contains([]string{"Guided", "Silent", "Even breathing", "Box breathing", "Morning", "Evening", "Sleep", "Mindfulness", "Letting go"}, r.Name) {
			return bad("Choose a supported meditation")
		}
		*r = mindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Minutes: r.Minutes}
	case "Mix":
		if r.Name == "" || len(r.Gains) != 7 || r.Minutes < 0 || r.Minutes > 720 || r.Fade < 0 || r.Fade > 30 {
			return bad("Name the mix and check the sleep and fade times")
		}
		for _, v := range r.Gains {
			if v < 0 || v > 100 {
				return bad("Check the mix levels")
			}
		}
		*r = mindRecord{Kind: r.Kind, At: r.At, Name: r.Name, Gains: r.Gains, Minutes: r.Minutes, Fade: r.Fade}
	}
	return nil
}
func mindAPI(a appRequest, op string, r *http.Request) (any, error) {
	var in mindInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch op {
	case "timer":
		in.client = wellbeingClient(r)
		return mindTimer(a, in)
	case "list":
		items, next, err := a.items(mindKinds(a.App), in.Cursor)
		if err != nil {
			return nil, err
		}
		return fields{"items": items, "nextCursor": next}, nil
	}
	in.Entry.VoiceSeconds = 0
	if (in.RemoveVoice || in.Voice != nil) && (a.App != mindJournal || op != "save" || in.RemoveVoice && in.Voice != nil) {
		return nil, bad("Check the recording")
	}
	if op == "voice" {
		return a.journalVoice(in)
	}
	x := appItem{Kind: in.Entry.Kind, Audience: "private"}
	if in.ID != "" {
		var err error
		x, err = a.get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if !x.Owned || !slices.Contains(mindKinds(a.App), x.Kind) {
			return nil, missing
		}
		if in.Version != x.Version {
			return nil, problem{409, "This entry changed. Reopen it to review the latest version."}
		}
	} else if in.Version != 0 {
		return nil, bad("Select an entry")
	}
	if op == "erase" {
		if !in.Confirm || x.ID == "" {
			return nil, bad("Confirm deletion")
		}
		return done, a.erase(x.ID, x.Version)
	}
	if x.Kind != in.Entry.Kind {
		return nil, bad("Choose the original category")
	}
	if x.Version > 0 {
		var old mindRecord
		if err := json.Unmarshal(x.Data, &old); err != nil {
			return nil, err
		}
		in.Entry.At = old.At
		in.Entry.Prompt = old.Prompt
		if !in.RemoveVoice {
			in.Entry.VoiceSeconds = old.VoiceSeconds
		}
	}
	if in.Voice != nil {
		if !validVoice(in.Voice) {
			return nil, bad("Record between one second and three minutes")
		}
		in.Entry.VoiceSeconds = (len(in.Voice) + voiceBytesPerSecond - 1) / voiceBytesPerSecond
	}
	if err := in.Entry.validate(a.App); err != nil {
		return nil, err
	}
	saved, err := a.save(x, in.Entry)
	if err != nil {
		return nil, err
	}
	if in.RemoveVoice || in.Voice != nil {
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app=$1 AND owner=$2 AND item=$3 AND slot='voice'", a.App, a.ID, saved.ID); err != nil {
			return nil, err
		}
		if in.Voice != nil {
			if err = storeAppAsset(a, saved.ID, "voice", voiceFormat, in.Voice); err != nil {
				return nil, err
			}
		}
	}
	return saved, nil
}
