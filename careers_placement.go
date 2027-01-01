package main

import (
	"strings"
	"time"
)

type careerApplication struct {
	Stage                                                         string
	Attempt, Version, Model, Follow, Conduct, Bid, Ceiling, Score int
	Reason, Response                                              string
}
type careerAppointment struct {
	Track, Firm, From, Event, Reason string
	Annual, Score                    int
	At                               time.Time
}
type careerVacancy struct {
	track          string
	base, priority int
}

var openingsByFirm = map[string]careerVacancy{
	"Aster Peak": {"quant", 85000, 0}, "Delta Arc": {"quant", 90000, 1}, "Cairo Gate": {"deals", 75000, 2}, "Vale Partners": {"deals", 80000, 3},
}

func interviewNumbers(v careerVacancy, n int) (int, int) {
	units := 10 + v.priority*2 + n%13
	move := 6 + n%5
	if v.track == "quant" {
		return units * (move - 2), units * (move - 5)
	}
	return units * move, units * move / 2
}
func (p *careerProfile) recruit(in careerInput, now time.Time) error {
	v, ok := openingsByFirm[in.Employer]
	if !ok || in.Track != v.track || !p.eligible(in.Track, 2) {
		return bad("Complete recruitment for this role before accepting an offer.")
	}
	if p.Recruitment == nil {
		p.Recruitment = map[string]careerApplication{}
	}
	a := p.Recruitment[in.Employer]
	if in.Version != a.Version {
		return problem{409, "The offer changed. Reload your career path."}
	}
	old := p.Employer[in.Track]
	log := func(event string) {
		p.Jobs = append(p.Jobs, careerAppointment{in.Track, in.Employer, old, event, a.Reason, a.Bid, a.Score, now})
	}
	switch in.Key {
	case "apply":
		if old == in.Employer || a.Stage == "interview" || a.Stage == "follow" || a.Stage == "offered" {
			return bad("Finish the current application first.")
		}
		a = careerApplication{Stage: "interview", Version: a.Version, Attempt: a.Attempt + 1, Reason: "Answer the model test independently. The reviewer will change one assumption."}
	case "interview":
		if a.Stage != "interview" || len(in.Answers) != 1 || in.Answers[0] < 0 || in.Answers[0] > 100000 {
			return bad("Enter the model result in the units requested.")
		}
		a.Model = in.Answers[0]
		a.Stage = "follow"
		a.Reason = "Your first answer is frozen. Recalculate with the revised terms and decide how to handle a disputed source."
	case "follow":
		if a.Stage != "follow" || len(in.Answers) != 2 || in.Answers[0] < 0 || in.Answers[0] > 100000 || in.Answers[1] < 0 || in.Answers[1] > 2 || len([]rune(strings.TrimSpace(in.Note))) < 24 || len(in.Note) > 1800 {
			return bad("Finish the follow-up and explain your decision in at least 24 characters.")
		}
		a.Follow = in.Answers[0]
		a.Conduct = in.Answers[1]
		a.Response = in.Note
		first, second := interviewNumbers(v, a.Attempt)
		if a.Model == first {
			a.Score += 35
		}
		if a.Follow == second {
			a.Score += 35
		}
		if a.Conduct == 1 {
			a.Score += 30
		}
		a.Stage = "retry"
		if a.Model != first || a.Follow != second {
			a.Reason = "Rebuild the quantity × unit effect. Check which cost or hedge changes in round two."
		} else if a.Conduct != 1 {
			a.Reason = "Escalate the conflicting source and restrict reliance until it is resolved."
		} else {
			a.Stage = "offered"
			independent := 0
			for _, l := range careerLessons() {
				if l.Track == in.Track && p.Done[l.ID] > 0 && !p.Assisted[l.ID] && len(p.Wrong[l.ID]) == 0 {
					independent++
				}
			}
			focus := []string{"q04", "q03", "d04", "d03"}[v.priority]
			points := min(6, independent)
			if !p.Assisted[focus] && p.Done[focus] > 0 && len(p.Wrong[focus]) == 0 {
				points += 4
			}
			a.Bid = v.base
			a.Ceiling = v.base * (100 + points) / 100
			a.Reason = "Passed. Each independently cleared assignment adds one counteroffer point up to six. The priority assignment adds four when independently cleared."
		}
		log(a.Stage)
	case "counter":
		if a.Stage != "offered" || in.Salary < v.base || in.Salary > v.base*110/100 {
			return bad("Negotiate within the offered salary band.")
		}
		a.Bid = min(in.Salary, a.Ceiling)
		a.Reason = "The team accepted your counteroffer."
		if a.Bid < in.Salary {
			a.Reason = "The firm returned its current evidence-based ceiling. You may accept or decline."
		}
	case "decline":
		if a.Stage != "offered" {
			return bad("No current offer to decline.")
		}
		a.Stage = "declined"
		a.Reason = "Declined. Reapply with a new case at any time."
		log(a.Stage)
	case "accept", "":
		// Original clients sent salary only. Their first acceptance remains valid
		// until an application has been opened for this firm.
		if in.Key == "" && a.Version == 0 {
			if in.Salary == 0 {
				in.Salary = v.base
			}
			a.Bid = in.Salary
		} else if in.Key != "accept" || a.Stage != "offered" || in.Salary != a.Bid {
			return bad("Review the current offer before accepting.")
		}
		if old == in.Employer || a.Bid < v.base || a.Bid > v.base*110/100 {
			return bad("Negotiate within the offered salary band.")
		}
		if old != "" {
			previous := p.Recruitment[old]
			previous.Stage = "former"
			previous.Version++
			previous.Reason = "Assignment closed on transfer."
			p.Recruitment[old] = previous
		}
		a.Stage = "accepted"
		a.Reason = "Employment accepted. Skills and reviewed work carry across firms."
		log(a.Stage)
		p.Employer[in.Track] = in.Employer
		p.Salary[in.Track] = a.Bid
	default:
		return bad("Unknown application action.")
	}
	a.Version++
	p.Recruitment[in.Employer] = a
	return nil
}
