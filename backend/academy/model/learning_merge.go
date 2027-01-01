package model

import (
	"lifeos/backend/internal/platform"
)

// Only the server records the immutable snapshot behind a slot. A package
// supplies filenames, never IDs of stored files or other members' snapshots.
func (h LearnHeader) AssetSource(slot string) string {
	if origin := h.Sources[slot]; origin != "" {
		return origin
	}
	if h.Media != "" {
		return h.Media
	}
	return h.Snapshot
}

func mergeCourseRows[T any](existing, patch []T, id func(T) string) []T {
	merged := append([]T(nil), existing...)
	index := make(map[string]int, len(existing))
	for i, x := range existing {
		index[id(x)] = i
	}
	for _, x := range patch {
		if i, ok := index[id(x)]; ok {
			merged[i] = x
		} else {
			merged = append(merged, x)
		}
	}
	return merged
}

// Keep source order, prerequisite checks and all stable progress IDs. Validate
// the aggregate again on both preview and publish under the same import lock.
func MergeCourse(previous LearnSnapshot, data *LearnBundle) (map[string]string, error) {
	base, c := previous.Course, &data.Course
	if c.Package != base.Package || c.Revision <= base.Revision {
		return nil, platform.Bad("Choose the same program and a higher revision")
	}
	if c.Summary == "" {
		c.Summary = base.Summary
	}
	c.Lessons = mergeCourseRows(base.Lessons, c.Lessons, func(x LearnLesson) string { return x.ID })
	c.Cards = mergeCourseRows(base.Cards, c.Cards, func(x LearnCard) string { return x.ID })
	c.Questions = mergeCourseRows(base.Questions, c.Questions, func(x LearnQuestion) string { return x.ID })
	sources := map[string]string{}
	reuse := func(name string) {
		if name == "" || data.Mimes[name] != "" || previous.Header.Mimes[name] == "" {
			return
		}
		data.Mimes[name] = previous.Header.Mimes[name]
		sources[name] = previous.Header.AssetSource(name)
	}
	for _, l := range c.Lessons {
		reuse(l.File)
	}
	for _, v := range c.Cards {
		reuse(v.Audio)
		reuse(v.Image)
	}
	if len(data.Mimes) > 4096 {
		return nil, platform.Bad("A merged course can have at most 4096 attachments")
	}
	return sources, c.Validate(data.Mimes)
}
