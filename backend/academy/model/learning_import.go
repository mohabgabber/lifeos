package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"strings"
)

var LearningSlots = make(chan bool, 2)

func LearnBegin(a platform.AppRequest, in LearnInput) (platform.AppFile, error) {
	if !LearnText(in.Name, 380) || in.Size <= 0 || in.Size > 2<<30 || strings.ContainsAny(in.Name, "/\\") {
		return platform.AppFile{}, platform.Bad("Choose a named file up to 2 GiB")
	}
	x, e := a.Save(platform.AppItem{Kind: "upload", Audience: "private"}, LearnUpload{Name: in.Name, Status: "Uploading"})
	if e != nil {
		return platform.AppFile{}, e
	}
	f, e := a.BeginFile(x.ID, "original", in.Fingerprint, in.Size)
	if e != nil {
		return f, e
	}
	if f.Item != x.ID {
		e = a.Erase(x.ID, x.Version)
	}
	return f, e
}

func LearnSummary(c LearnCourse, mimes map[string]string, sum string, size int64) LearnHeader {
	initialDue := 0
	var deck LearnDeck
	deck.HideDuplicates(c.Cards)
	for _, card := range c.Cards {
		if card.Lesson == "" && !deck.Hidden[card.ID] {
			initialDue++
			if card.Reverse {
				initialDue++
			}
		}
	}
	return LearnHeader{InitialDue: &initialDue, Title: c.Title, Summary: c.Summary, Package: c.Package, Revision: c.Revision, Lessons: len(c.Lessons), Cards: len(c.Cards), Questions: len(c.Questions), Mimes: mimes, Checksum: sum, Bytes: size}
}

func LearnStatus(x platform.AppItem, h LearnHeader) (string, LearnHeader, error) {
	var old LearnHeader
	if x.Version == 0 {
		return "New", old, nil
	}
	if e := json.Unmarshal(x.Data, &old); e != nil {
		return "", old, e
	}
	if old.Checksum == h.Checksum {
		return "Duplicate", old, nil
	}
	if h.Revision <= old.Revision {
		return "Conflict", old, nil
	}
	return "Update", old, nil
}
