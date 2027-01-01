package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
)

// Private, opaque UI checkpoints only. Never use these for XP, financial
// transactions, grades, entitlements or promotion gates. Each write references
// the previous head. A divergent offline edit becomes a separate branch.
type ExperienceHead struct {
	ID    string          `json:"id"`
	Head  string          `json:"head"`
	Base  string          `json:"base"`
	State json.RawMessage `json:"state"`
}

var HeadKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,96}$`)

func MergeExperience(heads []ExperienceHead, in ExperienceHead) ([]ExperienceHead, error) {
	if !HeadKey.MatchString(in.ID) || !HeadKey.MatchString(in.Head) || in.Base != "" && !HeadKey.MatchString(in.Base) || len(in.State) < 2 || in.State[0] != '{' || len(in.State) > 128<<10 || !json.Valid(in.State) {
		return nil, platform.Bad("Invalid checkpoint")
	}
	for _, v := range heads {
		if v.Head == in.Head {
			return heads, nil
		}
	}
	for i, v := range heads {
		if v.ID == in.ID {
			if v.Head == in.Base {
				heads[i] = in
				return heads, nil
			}
			in.ID = in.Head
			break
		}
	}
	if len(heads) >= 256 {
		return nil, platform.Bad("Checkpoint storage is full. Keep this save on the device.")
	}
	return append(heads, in), nil
}

func ExperienceCheckpoints(a platform.AppRequest, r *http.Request) (any, error) {
	var req struct {
		Save *ExperienceHead `json:"save"`
	}
	if err := platform.Decode(r, &req); err != nil {
		return nil, err
	}
	row, err := a.Personal("checkpoints-v1", "")
	if err != nil {
		return nil, err
	}
	heads := []ExperienceHead{}
	if row.Version > 0 {
		if !row.Owned || row.Audience != "private" || row.Kind != "checkpoints-v1" {
			return nil, platform.Forbidden
		}
		if err = json.Unmarshal(row.Data, &heads); err != nil {
			return nil, err
		}
	}
	if req.Save != nil {
		heads, err = MergeExperience(heads, *req.Save)
		if err != nil {
			return nil, err
		}
		if _, err = a.Save(row, heads); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"heads": heads}, nil
}
