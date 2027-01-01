package main

import (
	"encoding/json"
	"slices"
	"strings"
)

// Only aggregate, already marked responses. This type deliberately contains
// no prompts, question IDs, answer keys or free-response text.
type learnTotals struct {
	Points float64 `json:"points"`
	Graded int     `json:"graded"`
}
type learnTopicScore struct {
	Name string `json:"name"`
	learnTotals
}
type learnSessionScore struct {
	Submitted int64 `json:"submitted"`
	Timed     bool  `json:"timed"`
	Pending   int   `json:"pending"`
	learnTotals
}
type learnPerformance struct {
	Sessions []learnSessionScore `json:"sessions"`
	Topics   []learnTopicScore   `json:"topics"`
	Missed   int                 `json:"missed"`
	Unique   int                 `json:"unique"`
	learnTotals
	missedIDs map[string]bool
}

func recentPerformance(a appRequest, parent string, bank map[string]learnQuestion, current learnAttempt, rev int) (learnPerformance, error) {
	out := learnPerformance{Sessions: []learnSessionScore{}, Topics: []learnTopicScore{}, missedIDs: map[string]bool{}}
	topics := map[string]learnTotals{}
	seen := map[string]bool{}
	add := func(x learnAttempt) {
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
					out.missedIDs[id] = true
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
	rows, err := a.tx.QueryContext(a.ctx, appItemQuery+` AND i.owner=$2 AND i.parent=$3 AND i.kind='attempt' ORDER BY i.created DESC, i.id DESC LIMIT 19`, a.App, a.ID, parent)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		item, e := a.readItem(rows)
		if e != nil {
			return out, e
		}
		var attempt learnAttempt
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
	out.Missed = len(out.missedIDs)
	for k, v := range topics {
		out.Topics = append(out.Topics, learnTopicScore{k, v})
	}
	slices.SortFunc(out.Topics, func(a, b learnTopicScore) int {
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
