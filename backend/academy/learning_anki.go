package academy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/internal/platform"
	"os/exec"
	"strings"
	"time"
)

func unpackAnki(ctx context.Context, raw []byte, name, checksum string) (academymodel.LearnBundle, error) {
	b := academymodel.LearnBundle{Mimes: map[string]string{}, Files: map[string][]byte{}}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-I", "-S", "-c", academymodel.ReadAnki)
	cmd.Env = []string{"LC_ALL=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return b, err
	}
	if err = cmd.Start(); err != nil {
		return b, platform.Bad("Anki reader unavailable on this server")
	}
	output, readErr := io.ReadAll(io.LimitReader(out, 52<<20))
	out.Close()
	err = cmd.Wait()
	var result struct {
		Cards       []academymodel.LearnCard
		Media       map[string][]byte
		Events      [][3]int64
		Unsupported int
	}
	if err != nil || readErr != nil || json.Unmarshal(output, &result) != nil || len(result.Cards) == 0 {
		return b, platform.Bad("Could not read this Anki export. Try a smaller .apkg file or export with legacy support.")
	}
	if len(result.Cards) > 12000 || len(result.Events) > 10000 {
		return b, platform.Bad("Split the deck into exports of up to 12,000 cards and 10,000 reviews")
	}
	for key, raw := range result.Media {
		if !academymodel.CoursePath.MatchString(key) {
			return b, platform.Bad("Invalid attachment in Anki deck")
		}
		mime := learnMime(key, raw, int64(len(raw)))
		if !strings.HasPrefix(mime, "image/") && !strings.HasPrefix(mime, "audio/") {
			result.Unsupported++
			continue
		}
		b.Mimes[key] = mime
		b.Files[key] = raw
	}
	ids := map[string]bool{}
	for i := range result.Cards {
		c := &result.Cards[i]
		ids[c.ID] = true
		if b.Mimes[c.Image] == "" {
			c.Image = ""
		}
		if b.Mimes[c.Audio] == "" {
			c.Audio = ""
		}
	}
	for _, event := range result.Events {
		at := time.UnixMilli(event[0]).UTC()
		card := fmt.Sprintf("a%d", event[1])
		if !ids[card] || event[2] < 1 || event[2] > 4 || at.Year() < 1990 || at.After(time.Now().Add(24*time.Hour)) {
			continue
		}
		b.Reviews = append(b.Reviews, academymodel.ReviewEvent{ID: fmt.Sprintf("anki%d", event[0]), Card: card, Grade: []string{"", "Again", "Hard", "Good", "Easy"}[event[2]], At: event[0], Day: at.Format(time.DateOnly), Algorithm: academymodel.LearnAlgorithm, Revision: 1})
	}
	desc := fmt.Sprintf("Anki · %d reviews available. Custom templates are converted to plain text.", len(b.Reviews))
	if result.Unsupported > 0 {
		desc += fmt.Sprintf(" %d unsupported media or template references.", result.Unsupported)
	}
	b.Course = academymodel.LearnCourse{Package: "anki-" + checksum, Revision: 1, Title: strings.TrimSuffix(name, name[len(name)-5:]), Summary: desc, Cards: result.Cards, Lessons: []academymodel.LearnLesson{}, Questions: []academymodel.LearnQuestion{}}
	return b, b.Course.Validate(b.Mimes)
}
