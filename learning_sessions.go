package main

import (
	"encoding/json"
	"time"
	"unicode/utf8"
)

type studyCursor struct {
	Paragraph int    `json:"paragraph,omitempty"`
	Lesson    string `json:"lesson"`
	Page      int    `json:"page"`
	Second    int    `json:"second"`
	Version   int    `json:"version"`
}

func courseCursor(a appRequest, in learnInput, c learnCourse, p learnProgress, write bool) (studyCursor, error) {
	var value studyCursor
	row, err := a.personal("study-position", in.ID)
	if err != nil {
		return value, err
	}
	if row.Version > 0 {
		if err = json.Unmarshal(row.Data, &value); err != nil {
			return value, err
		}
		value.Version = row.Version
	}
	if !write {
		return value, nil
	}
	if in.Version != row.Version {
		return value, problem{409, "Study continued on another device"}
	}
	if in.Paragraph < 0 || in.Paragraph > 400000 || in.Note.Second < 0 || in.Note.Second > 604800 || in.Note.Page < 1 || in.Note.Page > 100000 {
		return value, bad("Check the study position")
	}
	for _, l := range c.Lessons {
		if l.ID != in.Lesson {
			continue
		}
		for _, requirement := range l.Requires {
			if !p.Done[requirement] {
				return value, forbidden
			}
		}
		now := time.Now()
		// A delayed background ping must never fill in time away from the lesson.
		if row.Version > 0 && value.Lesson == l.ID && in.Action == "active" {
			elapsed := now.Sub(row.Changed)
			if elapsed >= 5*time.Second && elapsed <= 60*time.Second {
				if err = studyDaily(a, in.ID, c.Title, l.Section, now, elapsed); err != nil {
					return value, err
				}
			}
		}
		value = studyCursor{Paragraph: in.Paragraph, Lesson: l.ID, Page: in.Note.Page, Second: in.Note.Second, Version: row.Version + 1}
		_, err = a.save(row, value)
		return value, err
	}
	return value, missing
}

// Aggregate consecutive, actively observed minutes into one private Daily entry.
// A protected library never contributes titles outside its own unlock boundary.
func studyDaily(a appRequest, id, title, subject string, now time.Time, elapsed time.Duration) error {
	if elapsed <= 0 || a.Protected || a.Session == "" {
		return nil
	}
	permission, err := (&server{}).appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "daily"})
	if err != nil {
		return err
	}
	if permission.check() != nil {
		return nil
	}
	if subject == "" {
		subject = "Study"
	}
	for len(subject) > 160 {
		_, n := utf8.DecodeLastRuneInString(subject)
		subject = subject[:len(subject)-n]
	}
	for len(title) > 340 {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	d := appRequest{a.ctx, a.tx, permission}
	// Use a keyed opaque grouping id to avoid leaking library identifiers into Daily.
	key, err := appProof("daily", a.ID, "study", a.App+"/"+id+"/"+subject+"/"+now.UTC().Format(time.DateOnly))
	if err != nil {
		return err
	}
	// Resolve this session back to the current course or book without placing a
	// library id in the Daily record. Title changes and duplicates are safe.
	reference, err := appProof("daily", a.ID, "study-link", a.App+"/"+id)
	if err != nil {
		return err
	}
	row, err := d.personal("work", digest(key))
	if err != nil {
		return err
	}
	end := now.UnixMilli()
	v := dailyRecord{Options: map[string]string{"study-link": reference}, Title: "Academy · " + title, Category: subject, Source: "Academy", Kind: "work", Done: true, Unit: "minutes", Zone: "UTC", Start: end - elapsed.Milliseconds(), End: end, Value: elapsed.Minutes()}
	if row.Version > 0 {
		var prior dailyRecord
		if err = json.Unmarshal(row.Data, &prior); err != nil {
			return err
		}
		if prior.Source != "Academy" || prior.Options["corrected"] == "yes" || prior.End >= end {
			return nil
		}
		if prior.End+5000 >= v.Start {
			v.Start = prior.Start
			v.Value = prior.Value + min(elapsed.Minutes(), float64(end-prior.End)/60000)
		} else {
			// Keep earlier, separate sessions in the day instead of counting time away.
			if _, err = d.save(appItem{Kind: "work", Audience: "private"}, prior); err != nil {
				return err
			}
		}
	}
	if err = v.validate(); err != nil {
		return nil
	}
	_, err = d.save(row, v)
	return err
}
