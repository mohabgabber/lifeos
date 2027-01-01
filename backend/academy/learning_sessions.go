package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"time"
	"unicode/utf8"
)

func courseCursor(a platform.AppRequest, in academymodel.LearnInput, c academymodel.LearnCourse, p academymodel.LearnProgress, write bool) (academymodel.StudyCursor, error) {
	var value academymodel.StudyCursor
	row, err := a.Personal("study-position", in.ID)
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
		return value, platform.Problem{Code: 409, Text: "Study continued on another device"}
	}
	if in.Paragraph < 0 || in.Paragraph > 400000 || in.Note.Second < 0 || in.Note.Second > 604800 || in.Note.Page < 1 || in.Note.Page > 100000 {
		return value, platform.Bad("Check the study position")
	}
	for _, l := range c.Lessons {
		if l.ID != in.Lesson {
			continue
		}
		for _, requirement := range l.Requires {
			if !p.Done[requirement] {
				return value, platform.Forbidden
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
		value = academymodel.StudyCursor{Paragraph: in.Paragraph, Lesson: l.ID, Page: in.Note.Page, Second: in.Note.Second, Version: row.Version + 1}
		_, err = a.Save(row, value)
		return value, err
	}
	return value, platform.Missing
}

// Aggregate consecutive, actively observed minutes into one private Daily entry.
// A protected library never contributes titles outside its own unlock boundary.
func studyDaily(a platform.AppRequest, id, title, subject string, now time.Time, elapsed time.Duration) error {
	if elapsed <= 0 || a.Protected || a.Session == "" {
		return nil
	}
	permission, err := (&platform.Server{}).AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "daily"})
	if err != nil {
		return err
	}
	if permission.Check() != nil {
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
	d := platform.AppRequest{Ctx: a.Ctx, Tx: a.Tx, AppSession: permission}
	// Use a keyed opaque grouping id to avoid leaking library identifiers into Daily.
	key, err := platform.AppProof("daily", a.ID, "study", a.App+"/"+id+"/"+subject+"/"+now.UTC().Format(time.DateOnly))
	if err != nil {
		return err
	}
	// Resolve this session back to the current course or book without placing a
	// library id in the Daily record. Title changes and duplicates are safe.
	reference, err := platform.AppProof("daily", a.ID, "study-link", a.App+"/"+id)
	if err != nil {
		return err
	}
	row, err := d.Personal("work", platform.Digest(key))
	if err != nil {
		return err
	}
	end := now.UnixMilli()
	v := dailyrecords.DailyRecord{Options: map[string]string{"study-link": reference}, Title: "Academy · " + title, Category: subject, Source: "Academy", Kind: "work", Done: true, Unit: "minutes", Zone: "UTC", Start: end - elapsed.Milliseconds(), End: end, Value: elapsed.Minutes()}
	if row.Version > 0 {
		var prior dailyrecords.DailyRecord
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
			if _, err = d.Save(platform.AppItem{Kind: "work", Audience: "private"}, prior); err != nil {
				return err
			}
		}
	}
	if err = v.Validate(); err != nil {
		return nil
	}
	_, err = d.Save(row, v)
	return err
}
