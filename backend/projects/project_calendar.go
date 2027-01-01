package projects

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	projectsmodel "lifeos/backend/projects/model"
	"slices"
	"strings"
	"time"
)

func projectToday(page *dailymodel.PlanPage, projects []ProjectRecord, me string, people dailymodel.PlanValues, now time.Time) {
	type pick struct {
		rank              int
		due, title, group string
		card              dailymodel.PlanCard
	}
	var all []pick
	today := now.Format(time.DateOnly)
	upcoming := now.AddDate(0, 0, 7).Format(time.DateOnly)
	done, planned := 0, 0
	for _, p := range projects {
		if p.Status != "Active" {
			continue
		}
		unlock := map[string]int{}
		for _, t := range p.Tasks {
			if t.Stage != "Done" && t.Dependency != "" {
				unlock[t.Dependency]++
			}
		}
		for _, t := range p.Tasks {
			if !t.Work() || !(t.Assignee == me || t.Assignee == "" && p.X.Owned) {
				continue
			}
			date := t.Due
			if at, ok := t.Deadline(); ok {
				date = at.In(now.Location()).Format(time.DateOnly)
			}
			group := ""
			score := 0
			switch {
			case t.Stage == "Done":
				if t.Completed != today {
					continue
				}
				done++
				planned++
				group = "Completed today"
			case t.Start != "" && t.Start > today || p.Blocked(t) || t.Stage == "Review" && t.Reviewer != "" && t.Reviewer != me:
				continue
			case date == today:
				score = 70
				group = "Due today"
				planned++
			case date != "" && date < today:
				score = 60
				group = "Overdue"
				planned++
			case t.Kind == "Milestone" && date != "" && date <= upcoming:
				group = "Upcoming milestones"
			case t.Stage == "Doing" || t.Start == today || unlock[t.ID] > 0 && (date == "" || date <= upcoming):
				score = 30
				group = "In progress"
				planned++
			default:
				continue
			}
			if score > 0 {
				score += min(12, unlock[t.ID]*4) + slices.Index(projectsmodel.ProjectPriorities, t.Priority)*3
			}
			card := p.card(t, me, people)
			card.Detail = strings.TrimSpace(p.Title + " · " + card.Detail)
			if unlock[t.ID] > 0 {
				card.Detail += fmt.Sprintf(" · Unblocks %d", unlock[t.ID])
			}
			all = append(all, pick{score, date, t.Title, group, card})
		}
	}
	slices.SortStableFunc(all, func(a, b pick) int {
		if a.rank != b.rank {
			return b.rank - a.rank
		}
		if a.due != b.due {
			return strings.Compare(a.due, b.due)
		}
		return strings.Compare(a.title, b.title)
	})
	var groups []dailymodel.PlanGroup
	for _, name := range []string{"Priorities", "Overdue", "Due today", "Upcoming milestones", "In progress", "Completed today"} {
		var rows []dailymodel.PlanCard
		for i, q := range all {
			category := q.group
			if i < 3 && q.rank > 0 {
				category = "Priorities"
			}
			if category == name {
				rows = append(rows, q.card)
			}
		}
		if len(rows) > 0 {
			groups = append(groups, dailymodel.PlanGroup{Name: name, Rows: rows})
		}
	}
	page.Title = "Today"
	page.Sub = fmt.Sprintf("%d / %d completed today", done, planned)
	if planned == 0 {
		page.Sub = "No personal tasks planned for today."
	}
	page.Groups = append(groups, page.Groups...)
}
