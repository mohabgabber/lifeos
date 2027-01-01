package main

// Only the server records the immutable snapshot behind a slot. A package
// supplies filenames, never IDs of stored files or other members' snapshots.
func (h learnHeader) assetSource(slot string) string {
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
func mergeCourse(previous learnSnapshot, data *learnBundle) (map[string]string, error) {
	base, c := previous.Course, &data.Course
	if c.Package != base.Package || c.Revision <= base.Revision {
		return nil, bad("Choose the same program and a higher revision")
	}
	if c.Summary == "" {
		c.Summary = base.Summary
	}
	c.Lessons = mergeCourseRows(base.Lessons, c.Lessons, func(x learnLesson) string { return x.ID })
	c.Cards = mergeCourseRows(base.Cards, c.Cards, func(x learnCard) string { return x.ID })
	c.Questions = mergeCourseRows(base.Questions, c.Questions, func(x learnQuestion) string { return x.ID })
	sources := map[string]string{}
	reuse := func(name string) {
		if name == "" || data.Mimes[name] != "" || previous.Header.Mimes[name] == "" {
			return
		}
		data.Mimes[name] = previous.Header.Mimes[name]
		sources[name] = previous.Header.assetSource(name)
	}
	for _, l := range c.Lessons {
		reuse(l.File)
	}
	for _, v := range c.Cards {
		reuse(v.Audio)
		reuse(v.Image)
	}
	if len(data.Mimes) > 4096 {
		return nil, bad("A merged course can have at most 4096 attachments")
	}
	return sources, c.validate(data.Mimes)
}
