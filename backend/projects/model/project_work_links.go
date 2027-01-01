package model

import (
	"fmt"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
)

// Snapshot the planning inputs only. Background imports (screen samples,
// position, etc.) should never invalidate a calendar draft.
var CalendarKinds = []string{"task", "event", "appointment", "shift", "block", "plan", "routine"}

func CalendarRevision(list []platform.AppItem) string {
	keys := []string{}
	for _, x := range list {
		if slices.Contains(CalendarKinds, x.Kind) {
			keys = append(keys, fmt.Sprintf("%s/%d", x.ID, x.Version))
		}
	}
	slices.Sort(keys)
	return platform.Digest(strings.Join(keys, "|"))
}
