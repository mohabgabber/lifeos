package journal

import (
	"lifeos/backend/internal/platform"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
)

var diaryID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")

type diaryDocument struct {
	Schema int          `json:"schema"`
	Cover  string       `json:"cover,omitempty"`
	Blocks []diaryBlock `json:"blocks"`
}

type diaryBlock struct {
	ID        string      `json:"id"`
	Type      string      `json:"type"`
	Text      string      `json:"text,omitempty"`
	Checked   bool        `json:"checked,omitempty"`
	Media     []string    `json:"media,omitempty"`
	Reference *int        `json:"reference,omitempty"`
	Marks     []diaryMark `json:"marks,omitempty"`
}

type diaryMark struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Style string `json:"style"`
	URL   string `json:"url,omitempty"`
}

type diaryAppearance struct {
	Theme   string  `json:"theme"`
	Font    string  `json:"font"`
	Size    float64 `json:"size"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Texture bool    `json:"texture"`
}

func (v *diaryAppearance) valid() bool {
	return v != nil && slices.Contains([]string{"Paper", "Sepia", "Midnight", "Forest", "AMOLED"}, v.Theme) &&
		slices.Contains([]string{"Serif", "Modern", "Handwriting"}, v.Font) && v.Size >= 14 && v.Size <= 34 && v.Width >= 480 && v.Width <= 1100 && v.Height >= 1.1 && v.Height <= 2.2
}

// Store formatting as inert data. UTF-16 offsets match Flutter selection indices.
// Each attachment belongs to exactly one block. The searchable projection stays
// readable to older clients, but they cannot silently strip formatting on edit.
func (in diaryInput) validateDocument() error {
	invalid := platform.Bad("Check your entry formatting and attachments")
	if len(in.Title) > 1000 {
		return platform.Bad("Choose a shorter title")
	}
	d := in.Document
	if d == nil {
		return nil
	}
	if d.Schema != 1 || len(d.Blocks) == 0 || len(d.Blocks) > 1500 {
		return invalid
	}
	seen := map[string]bool{}
	media := map[string]bool{}
	refs := map[int]bool{}
	marks := 0
	var text []string
	for _, b := range d.Blocks {
		if !diaryID.MatchString(b.ID) || seen[b.ID] {
			return invalid
		}
		seen[b.ID] = true
		if b.Checked && b.Type != "check" {
			return invalid
		}
		if b.Type != "reference" && b.Reference != nil {
			return invalid
		}
		if b.Type != "gallery" && b.Type != "photo" && b.Type != "voice" && len(b.Media) > 0 {
			return invalid
		}
		switch b.Type {
		case "paragraph", "quote", "heading", "check", "bullet", "number":
			text = append(text, b.Text)
			marks += len(b.Marks)
			if marks > 2500 {
				return invalid
			}
			if len(b.Marks) == 0 {
				continue
			}
			units := utf16.Encode([]rune(b.Text))
			valid := func(at int) bool {
				return at >= 0 && at <= len(units) && (at == len(units) || units[at] < 0xdc00 || units[at] > 0xdfff)
			}
			for _, m := range b.Marks {
				if !valid(m.Start) || !valid(m.End) || m.End <= m.Start {
					return invalid
				}
				switch m.Style {
				case "bold", "italic", "highlight":
					if m.URL != "" {
						return invalid
					}
				case "link":
					u, err := url.Parse(m.URL)
					if err != nil || len(m.URL) > 2048 || u.Hostname() == "" || u.Scheme != "https" || u.User != nil {
						return invalid
					}
				default:
					return invalid
				}
			}
			continue
		case "reference":
			if b.Reference == nil || *b.Reference < 0 || *b.Reference >= len(in.Refs) || refs[*b.Reference] {
				return invalid
			}
			refs[*b.Reference] = true
		case "photo", "voice", "gallery":
			if len(b.Media) == 0 || (b.Type != "gallery" && len(b.Media) != 1) {
				return invalid
			}
			for _, id := range b.Media {
				if media[id] || !slices.Contains(in.Media, id) {
					return invalid
				}
				media[id] = true
			}
		case "divider":
		default:
			return invalid
		}
		if len(b.Marks) > 0 || b.Text != "" {
			return invalid
		}
	}
	if len(refs) != len(in.Refs) || len(media) != len(in.Media) || (d.Cover != "" && !media[d.Cover]) || in.Text != strings.Join(text, "\n") {
		return invalid
	}
	return nil
}
