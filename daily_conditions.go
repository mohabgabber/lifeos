package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

func (v dailyRecord) needsRoutine() bool {
	return v.Options["focusWhen"] == "Completion" || v.Options["routineStatus"] != ""
}

func (v dailyRecord) validateConditions() error {
	switch v.Options["shiftWindow"] {
	case "", "during", "outside":
	default:
		return bad("Choose when a shift should allow focus")
	}
	switch v.Options["routineStatus"] {
	case "", "done", "pending":
	default:
		return bad("Choose a valid routine condition")
	}
	if v.Options["focusWhen"] == "Completion" && v.Options["routineStatus"] != "" {
		return bad("Use either a completion trigger or a routine condition")
	}
	if v.needsRoutine() {
		n, err := strconv.Atoi(v.Options["routineVersion"])
		if err != nil || n < 1 || strconv.Itoa(n) != v.Options["routineVersion"] || !dailyKey.MatchString(v.Options["focusRoutine"]) {
			return bad("Select a saved routine and its current version")
		}
	}
	return nil
}

// Bind approval to a specific plan. A rename, edited step, deletion or ownership
// change cannot silently repurpose a condition, including a negative one.
func (a appRequest) focusRoutineCurrent(v dailyRecord) (bool, error) {
	row, e := a.get(v.Options["focusRoutine"], false)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if !row.Owned || row.Kind != "routine" || strconv.Itoa(row.Version) != v.Options["routineVersion"] {
		return false, nil
	}
	var plan dailyRecord
	if e = json.Unmarshal(row.Data, &plan); e != nil {
		return false, e
	}
	return !plan.Done && len(plan.Steps) > 0, nil
}

// Only finished runs get a server-generated parent. Manual notes, imports
// and older unversioned completions cannot act as automation inputs.
func (a appRequest) completionKey(id, revision string) (string, error) {
	proof, e := appProof("daily", a.ID, "routine-finished", id+"\x00"+revision)
	if e != nil {
		return "", e
	}
	return digest(proof), nil
}

func (a appRequest) routineException(v dailyRecord, at time.Time) (string, error) {
	valid, e := a.focusRoutineCurrent(v)
	if e != nil {
		return "", e
	}
	if !valid {
		return "Routine changed", nil
	}
	if v.Options["focusWhen"] == "Completion" {
		return "", nil
	}
	parent, e := a.completionKey(v.Options["focusRoutine"], v.Options["routineVersion"])
	if e != nil {
		return "", e
	}
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.parent=$3 AND i.kind='completion' AND i.created >= $4 ORDER BY i.created DESC", a.App, a.ID, parent, at.Add(-27*time.Hour))
	if e != nil {
		return "", e
	}
	defer rows.Close()
	finished := false
	for rows.Next() {
		row, e := a.readItem(rows)
		if e != nil {
			return "", e
		}
		var completion dailyRecord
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

func (a appRequest) focusAfterCompletion(id, revision string, due, now time.Time) error {
	enabled, e := a.canScheduleFocus("Completion")
	if e != nil || !enabled {
		return e
	}
	for _, kind := range []string{"profile", "rule"} {
		if err := a.eachDaily(kind, func(row appItem, v dailyRecord) error {
			if v.approvedFocus() && v.Options["focusWhen"] == "Completion" && v.Options["focusRoutine"] == id && v.Options["routineVersion"] == revision {
				return a.beginScheduledFocus(row, v, due, now)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}
