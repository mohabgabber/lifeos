package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
)

func MusicOfferedQueue(a platform.AppRequest, nonce string, data []byte, item string) (MusicQueue, error) {
	var q MusicQueue
	b, err := platform.AppSeal("music", a.ID, "move/"+nonce, data, false)
	if err != nil {
		return q, err
	}
	if json.Unmarshal(b, &q) != nil || q.Index < 0 || q.Index >= len(q.IDs) || q.IDs[q.Index] != item {
		return q, platform.Missing
	}
	if err = q.KeepPlayable(a); err != nil {
		return q, err
	}
	if len(q.IDs) == 0 || q.IDs[q.Index] != item {
		return q, platform.Missing
	}
	return q, nil
}
