package sessions

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
)

func MindAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	var in dailymodel.MindInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	switch op {
	case "timer":
		in.Client = dailymodel.WellbeingClient(r)
		return MindTimer(a, in)
	case "list":
		items, next, err := a.Items(dailymodel.MindKinds(a.App), in.Cursor)
		if err != nil {
			return nil, err
		}
		return platform.Fields{"items": items, "nextCursor": next}, nil
	}
	in.Entry.VoiceSeconds = 0
	if (in.RemoveVoice || in.Voice != nil) && (a.App != platform.MindJournal || op != "save" || in.RemoveVoice && in.Voice != nil) {
		return nil, platform.Bad("Check the recording")
	}
	if op == "voice" {
		return dailymodel.JournalVoice(a, in)
	}
	x := platform.AppItem{Kind: in.Entry.Kind, Audience: "private"}
	if in.ID != "" {
		var err error
		x, err = a.Get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if !x.Owned || !slices.Contains(dailymodel.MindKinds(a.App), x.Kind) {
			return nil, platform.Missing
		}
		if in.Version != x.Version {
			return nil, platform.Problem{Code: 409, Text: "This entry changed. Reopen it to review the latest version."}
		}
	} else if in.Version != 0 {
		return nil, platform.Bad("Select an entry")
	}
	if op == "erase" {
		if !in.Confirm || x.ID == "" {
			return nil, platform.Bad("Confirm deletion")
		}
		return platform.Done, a.Erase(x.ID, x.Version)
	}
	if x.Kind != in.Entry.Kind {
		return nil, platform.Bad("Choose the original category")
	}
	if x.Version > 0 {
		var old dailymodel.MindRecord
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
		if !dailymodel.ValidVoice(in.Voice) {
			return nil, platform.Bad("Record between one second and three minutes")
		}
		in.Entry.VoiceSeconds = (len(in.Voice) + dailymodel.VoiceBytesPerSecond - 1) / dailymodel.VoiceBytesPerSecond
	}
	if err := in.Entry.Validate(a.App); err != nil {
		return nil, err
	}
	saved, err := a.Save(x, in.Entry)
	if err != nil {
		return nil, err
	}
	if in.RemoveVoice || in.Voice != nil {
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app=$1 AND owner=$2 AND item=$3 AND slot='voice'", a.App, a.ID, saved.ID); err != nil {
			return nil, err
		}
		if in.Voice != nil {
			if err = platform.StoreAppAsset(a, saved.ID, "voice", dailymodel.VoiceFormat, in.Voice); err != nil {
				return nil, err
			}
		}
	}
	return saved, nil
}
