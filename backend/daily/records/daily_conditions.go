package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"strconv"
	"time"
)

func (v DailyRecord) NeedsRoutine() bool {
	return v.Options["focusWhen"] == "Completion" || v.Options["routineStatus"] != ""
}

func (v DailyRecord) validateConditions() error {
	switch v.Options["shiftWindow"] {
	case "", "during", "outside":
	default:
		return platform.Bad("Choose when a shift should allow focus")
	}
	switch v.Options["routineStatus"] {
	case "", "done", "pending":
	default:
		return platform.Bad("Choose a valid routine condition")
	}
	if v.Options["focusWhen"] == "Completion" && v.Options["routineStatus"] != "" {
		return platform.Bad("Use either a completion trigger or a routine condition")
	}
	if v.NeedsRoutine() {
		n, err := strconv.Atoi(v.Options["routineVersion"])
		if err != nil || n < 1 || strconv.Itoa(n) != v.Options["routineVersion"] || !dailymodel.DailyKey.MatchString(v.Options["focusRoutine"]) {
			return platform.Bad("Select a saved routine and its current version")
		}
	}
	return nil
}

// Bind approval to a specific plan. A rename, edited step, deletion or ownership
// change cannot silently repurpose a condition, including a negative one.
func FocusRoutineCurrent(a platform.AppRequest, v DailyRecord) (bool, error) {
	row, e := a.Get(v.Options["focusRoutine"], false)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !row.Owned || row.Kind != "routine" || strconv.Itoa(row.Version) != v.Options["routineVersion"] {
		return false, nil
	}
	var plan DailyRecord
	if e = json.Unmarshal(row.Data, &plan); e != nil {
		return false, e
	}
	return !plan.Done && len(plan.Steps) > 0, nil
}

func routineException(a platform.AppRequest, v DailyRecord, at time.Time) (string, error) {
	valid, e := FocusRoutineCurrent(a, v)
	if e != nil {
		return "", e
	}
	if !valid {
		return "Routine changed", nil
	}
	if v.Options["focusWhen"] == "Completion" {
		return "", nil
	}
	parent, e := dailymodel.CompletionKey(a, v.Options["focusRoutine"], v.Options["routineVersion"])
	if e != nil {
		return "", e
	}
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.parent=$3 AND i.kind='completion' AND i.created >= $4 ORDER BY i.created DESC", a.App, a.ID, parent, at.Add(-27*time.Hour))
	if e != nil {
		return "", e
	}
	defer rows.Close()
	finished := false
	for rows.Next() {
		row, e := a.ReadItem(rows)
		if e != nil {
			return "", e
		}
		var completion DailyRecord
		if e = json.Unmarshal(row.Data, &completion); e != nil {
			return "", e
		}
		if completion.End <= at.UnixMilli() && time.UnixMilli(completion.End).In(at.Location()).Format(time.DateOnly) == at.Format(time.DateOnly) {
			finished = true
			break
		}
	}
	if e = rows.Err(); e != nil {
		return "", e
	}
	if v.Options["routineStatus"] == "done" && !finished {
		return "Routine not finished", nil
	}
	if v.Options["routineStatus"] == "pending" && finished {
		return "Routine already finished", nil
	}
	return "", nil
}
