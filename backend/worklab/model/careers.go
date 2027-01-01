package model

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"lifeos/backend/careers_data"
	"lifeos/backend/internal/platform"
	"sync"
	"time"
)

const CareerSource = "European Central Bank · Euro foreign exchange reference rates · 4 Jan 1999 – 31 Dec 2025 · units per EUR"

type careerQuestion struct {
	Prompt, Explanation, Hint string
	Options                   []string
	Answer                    int
}

type CareerLesson struct {
	ID, Track, Skill, Title, Lesson, Assignment, Tool string
	Stage                                             int
	Questions                                         []careerQuestion
}

var CareerLessons = sync.OnceValue(func() []CareerLesson {
	var lessons []CareerLesson
	if err := json.Unmarshal(careerdata.Missions, &lessons); err != nil {
		panic(err)
	}
	return lessons
})

type CareerInput struct {
	ID, Track, Employer, Note, Key string
	Answers                        []int
	Assisted                       bool
	Settings                       map[string]bool
	Content                        *string
	Version                        int
	Salary                         int
}

// One deterministic private row per member and document. Concurrent first saves
// contend on the same primary key. Later edits require the version read by the editor.
func CareerRow(a platform.AppRequest, key string, write bool) (platform.AppItem, error) {
	h := sha256.Sum256([]byte("careers/" + a.ID + "/" + key))
	id := base64.RawURLEncoding.EncodeToString(h[:])
	x, err := a.Get(id, write)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.AppItem{ID: id, Kind: key, Audience: "private"}, nil
	}
	if err != nil {
		return x, err
	}
	if !x.Owned || x.Audience != "private" || x.Kind != key {
		return x, platform.Forbidden
	}
	return x, nil
}

type SkillAttempt struct {
	ID    string
	At    time.Time
	Wrong []int
	Help  bool
	Note  string
}
