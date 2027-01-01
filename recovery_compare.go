package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

type versionDelta struct {
	Now  string `json:"now"`
	Then string `json:"then"`
	Part string `json:"part,omitempty"`
}

func compareVersion(a appRequest, kind, id string, raw []byte, op string, rev int, part string) (fields, error) {
	cur, e := a.get(id, op != "compare")
	if errors.Is(e, sql.ErrNoRows) {
		cur = appItem{}
	} else if e != nil {
		return nil, e
	}
	if cur.Version > 0 && (!cur.Owned || cur.Kind != kind) {
		return nil, missing
	}
	if op != "compare" && (cur.Version != rev || rev == 0 || cur.Audience != "private") {
		return nil, problem{409, "This version changed or is shared. Compare again or restore a private copy."}
	}
	if op == "part" && part == "" {
		return nil, bad("Choose a change to restore")
	}
	rows := []versionDelta{}
	editable := cur.Version > 0 && cur.Audience == "private"
	add := func(now, then, key string) {
		if !editable {
			key = ""
		}
		if now != then {
			rows = append(rows, versionDelta{trimTextLimit(now, 500), trimTextLimit(then, 500), key})
		}
	}
	found := false
	switch kind {
	case "playlist":
		var old, now musicMix
		if json.Unmarshal(raw, &old) != nil || cur.Version > 0 && json.Unmarshal(cur.Data, &now) != nil {
			return nil, missing
		}
		add(now.Name, old.Name, "")
		titles := map[string]string{}
		// Read only visible track metadata. Do not expose inaccessible titles.
		ids := append(slices.Clone(old.IDs), now.IDs...)
		if len(ids) > 0 {
			rs, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind IN ('track','episode') AND i.id=ANY($3)", a.App, a.ID, ids)
			if err != nil {
				return nil, err
			}
			for rs.Next() {
				x, err := a.readItem(rs)
				if err != nil {
					rs.Close()
					return nil, err
				}
				var t struct{ Title string }
				if json.Unmarshal(x.Data, &t) == nil {
					titles[x.ID] = t.Title
				}
			}
			rs.Close()
			if rs.Err() != nil {
				return nil, rs.Err()
			}
		}
		missingTrack := map[string]int{}
		for _, track := range now.IDs {
			missingTrack[track]++
		}
		for i, track := range old.IDs {
			missingTrack[track]--
			if missingTrack[track] >= 0 {
				continue
			}
			if titles[track] == "" {
				add("", "Unavailable recording", "")
				continue
			}
			key := strconv.Itoa(i)
			add("", fmt.Sprintf("%d · %s", i+1, titles[track]), key)
			if op == "part" && part == key && now.Rule == "" {
				now.IDs = slices.Insert(now.IDs, min(i, len(now.IDs)), track)
				if e = playlistIDs(a, now.IDs, false); e != nil {
					return nil, e
				}
				if _, e = a.save(cur, now); e != nil {
					return nil, e
				}
				found = true
				break
			}
		}
		for _, track := range now.IDs {
			if missingTrack[track] > 0 {
				add(firstTextValue(titles[track], "Unavailable recording"), "", "")
				missingTrack[track]--
			}
		}
		if len(rows) == 0 && !slices.Equal(old.IDs, now.IDs) {
			add("Current order", "Earlier order", "")
		}
	case "project":
		var old, now projectData
		if json.Unmarshal(raw, &old) != nil || cur.Version > 0 && json.Unmarshal(cur.Data, &now) != nil {
			return nil, missing
		}
		add(now.Title, old.Title, "")
		add(now.Goal, old.Goal, "")
		seen := map[string]bool{}
		pos := map[string]int{}
		for i, t := range now.Tasks {
			pos[t.ID] = i
		}
		describe := func(t projectTask) string {
			return fmt.Sprintf("%s · %s · %s · %s %s", t.Title, t.Stage, t.Due, t.Priority, t.Description)
		}
		for _, t := range old.Tasks {
			seen[t.ID] = true
			i, ok := pos[t.ID]
			before := ""
			if ok {
				before = describe(now.Tasks[i])
			}
			add(before, describe(t), t.ID)
			if op == "part" && part == t.ID {
				// Keep the original membership private and retain recorded time.
				t.Assignee, t.Reviewer = "", ""
				if ok {
					t.Logged = now.Tasks[i].Logged
					now.Tasks[i] = t
				} else {
					now.Tasks = append(now.Tasks, t)
				}
				p := projectRecord{projectData: now, x: cur}
				if e = p.persist(a); e != nil {
					return nil, e
				}
				found = true
				break
			}
		}
		for _, t := range now.Tasks {
			if !seen[t.ID] {
				add(describe(t), "", "")
			}
		}
	case "course":
		var past, latest learnHeader
		if cur.Version == 0 || json.Unmarshal(raw, &past) != nil || json.Unmarshal(cur.Data, &latest) != nil || latest.Package != past.Package {
			return nil, missing
		}
		old, err := learnVersion(a, past.Snapshot)
		if err != nil {
			return nil, err
		}
		live, err := learnVersion(a, latest.Snapshot)
		if err != nil {
			return nil, err
		}
		add(latest.Title, past.Title, "")
		add(latest.Summary, past.Summary, "")
		target := live.Course
		for _, lesson := range old.Course.Lessons {
			i := slices.IndexFunc(live.Course.Lessons, func(v learnLesson) bool { return v.ID == lesson.ID })
			before := ""
			if i >= 0 {
				v := live.Course.Lessons[i]
				before = v.Title + "\n" + v.Text
			}
			add(before, lesson.Title+"\n"+lesson.Text, "lesson/"+lesson.ID)
			if op == "part" && part == "lesson/"+lesson.ID {
				if i >= 0 {
					target.Lessons[i] = lesson
				} else {
					target.Lessons = append(target.Lessons, lesson)
				}
				found = true
			}
		}
		for _, card := range old.Course.Cards {
			i := slices.IndexFunc(live.Course.Cards, func(v learnCard) bool { return v.ID == card.ID })
			before := ""
			if i >= 0 {
				v := live.Course.Cards[i]
				before = v.Front + "\n" + v.Back
			}
			add(before, card.Front+"\n"+card.Back, "card/"+card.ID)
			if op == "part" && part == "card/"+card.ID {
				if i >= 0 {
					target.Cards[i] = card
				} else {
					target.Cards = append(target.Cards, card)
				}
				found = true
			}
		}
		add(fmt.Sprintf("%d questions", latest.Questions), fmt.Sprintf("%d questions", past.Questions), "")
		if op == "restore" || found {
			source := latest
			if op == "restore" {
				target = old.Course
				source = past
			}
			target.Revision = latest.Revision + 1
			if e = target.validate(source.Mimes); e != nil {
				return nil, e
			}
			blob, err := json.Marshal(target)
			if err != nil {
				return nil, err
			}
			header := learnSummary(target, source.Mimes, digest(string(blob)), source.Bytes)
			header.Media = firstTextValue(source.Media, source.Snapshot)
			header.Previous = latest.Snapshot
			header.Snapshot = randomID()
			header.Reminder = latest.Reminder
			if _, e = a.save(appItem{ID: header.Snapshot, Kind: "snapshot", Audience: "private", Parent: id}, learnSnapshot{Header: header, Course: target}); e != nil {
				return nil, e
			}
			if e = a.reviseStudyTimes(id, target); e != nil {
				return nil, e
			}
			if _, e = a.save(cur, header); e != nil {
				return nil, e
			}
		}
	default:
		return nil, missing
	}
	if op == "part" && !found {
		return nil, problem{409, "This change is no longer available. Compare again."}
	}
	return fields{"current": cur.Version, "rows": rows}, nil
}
