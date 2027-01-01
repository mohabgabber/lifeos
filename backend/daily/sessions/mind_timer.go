package sessions

import (
	"encoding/json"
	activitypkg "lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"time"
)

func MindTimer(a platform.AppRequest, in dailymodel.MindInput) (any, error) {
	item, err := a.Personal("timer", "focus")
	if err != nil {
		return nil, err
	}
	state := dailymodel.DefaultFocus()
	if item.Version > 0 {
		if err = json.Unmarshal(item.Data, &state); err != nil {
			return nil, err
		}
	}
	now := time.Now().UnixMilli()
	device := platform.DeviceID(a.Session)
	state.PendingSuffix(&in, item.Version, device)
	changed := state.Advance(now, false)
	if changed {
		if e := activitypkg.Notice(a, "interval", platform.RandomID()); e != nil {
			return nil, e
		}
	}
	stale := in.Command != "" && (changed || in.Version != item.Version)
	if in.Command != "" && !stale {
		if in.Command == "offline" {
			err = state.Replay(in.Offline, now, device)
		} else {
			err = state.Change(in, now, device)
		}
		if err != nil {
			return nil, err
		}
		receipt := in.Receipt
		if in.Command == "offline" && len(in.Offline) > 0 {
			receipt = in.Offline[len(in.Offline)-1].Receipt
		}
		if dailymodel.DailyKey.MatchString(receipt) {
			state.OfflineID, state.OfflineOwner, state.OfflineRevision = receipt, device, item.Version+1
		}
		if in.Client != "" {
			state.Device = in.Client
		}
		changed = true
	}
	notify := false
	if in.Listen && state.AlertAt != 0 && state.AlertDevice == device {
		notify = state.Claim(device, now)
		changed = true
	}
	if changed {
		if item, err = a.Save(item, state); err != nil {
			return nil, err
		}
	}
	owner := "off"
	if state.AlertDevice != "" {
		owner = "other"
	}
	if state.AlertDevice == device {
		owner = "here"
	}
	state.AlertDevice = ""
	state.OfflineID, state.OfflineOwner, state.OfflineRevision = "", "", 0
	state.Previous = nil
	state.AlertAt = 0
	// Omit unchanged history on frequent foreground polls.
	if in.Command == "" && in.Version == item.Version && item.Version > 0 {
		state.History = nil
		state.Segments = nil
	}
	return platform.Fields{"timer": state, "version": item.Version, "now": now, "alerts": owner, "notify": notify, "stale": stale}, nil
}
