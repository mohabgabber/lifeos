package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
)

// Only aggregate, already marked responses. This type deliberately contains
// no prompts, question IDs, answer keys or free-response text.
type LearnTotals struct {
	Points float64 `json:"points"`
	Graded int     `json:"graded"`
}

type LearnTopicScore struct {
	Name string `json:"name"`
	LearnTotals
}

type learnSessionScore struct {
	Submitted int64 `json:"submitted"`
	Timed     bool  `json:"timed"`
	Pending   int   `json:"pending"`
	LearnTotals
}

type LearnPerformance struct {
	Sessions []learnSessionScore `json:"sessions"`
	Topics   []LearnTopicScore   `json:"topics"`
	Missed   int                 `json:"missed"`
	Unique   int                 `json:"unique"`
	LearnTotals
	MissedIDs map[string]bool `json:"-"`
}

func RecentPerformance(a platform.AppRequest, parent string, bank map[string]LearnQuestion, current LearnAttempt, rev int) (LearnPerformance, error) {
	out := LearnPerformance{Sessions: []learnSessionScore{}, Topics: []LearnTopicScore{}, MissedIDs: map[string]bool{}}
	topics := map[string]LearnTotals{}
	seen := map[string]bool{}
	add := func(x LearnAttempt) {
		if x.Submitted == 0 || x.Revision != rev {
			return
		}
		row := learnSessionScore{Submitted: x.Submitted, Timed: x.Deadline > 0}
		for id, result := range x.Results {
			q, ok := bank[id]
			if !ok {
				continue
			}
			if result.Self {
				row.Pending++
				continue
			}
			// Newest marked response wins. A later correct answer retires a miss.
			if !seen[id] {
				seen[id] = true
				if result.Score < 1 {
					out.MissedIDs[id] = true
				}
			}
			name := strings.TrimSpace(q.Topic)
			if name == "" {
				name = "General"
			}
			summary := topics[name]
			summary.Graded++
			summary.Points += result.Score
			topics[name] = summary
			row.Graded++
			row.Points += result.Score
		}
		out.Graded += row.Graded
		out.Points += row.Points
		out.Sessions = append(out.Sessions, row)
	}
	if current.Revision != rev || current.Submitted == 0 {
		return out, nil
	}
	add(current)
	// A new attempt archives the prior one. Fetch at most 19 private records
	// and decrypt them one by one, only when the reader requests a report.
	rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+` AND i.owner=$2 AND i.parent=$3 AND i.kind='attempt' ORDER BY i.created DESC, i.id DESC LIMIT 19`, a.App, a.ID, parent)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		item, e := a.ReadItem(rows)
		if e != nil {
			return out, e
		}
		var attempt LearnAttempt
		if e = json.Unmarshal(item.Data, &attempt); e != nil {
			return out, e
		}
		if attempt.Revision != rev {
			break
		}
		add(attempt)
	}
	if e := rows.Err(); e != nil {
		return out, e
	}
	out.Unique = len(seen)
	out.Missed = len(out.MissedIDs)
	for k, v := range topics {
		out.Topics = append(out.Topics, LearnTopicScore{k, v})
	}
	slices.SortFunc(out.Topics, func(a, b LearnTopicScore) int {
		x, y := a.Points*float64(b.Graded), b.Points*float64(a.Graded)
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}
