package model

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Course additions are deterministic templates. They never generate an
// assessment key from prose or send an author's package to a model.
type academyExample struct {
	Model      string
	Objective  string
	Prediction string
	Worked     string
	Hint       string
	Unit       string
	Question   func(int) (string, float64)
}

var academyExamples = []academyExample{
	{"regression", "Interpret a fitted slope.", "If the last observation moves down, can a positive trend become flatter?", "For x = 1 through 5 and y = 2, 4, 6, 8, 8, the centered cross-product sum is 16. Divide by 10 to get a slope of 1.6.", "Center x first. Only the final observation changes.", "y per x", func(n int) (string, float64) {
		return fmt.Sprintf("Fit y = a + bx by least squares. For x = 1,2,3,4,5 and y = 2,4,6,8,%d, calculate b.", n), float64(n) / 5
	}},
	{"sampling", "Predict the precision of a sample mean.", "Will four times as many independent observations halve the standard error?", "With population standard deviation 12 and nine independent observations, 12 divided by the square root of 9 gives 4.", "Use the square root of sample size, not sample size itself.", "units", func(n int) (string, float64) {
		return fmt.Sprintf("Population standard deviation is 12. For %d independent draws, calculate the standard error of the mean.", n), 12 / math.Sqrt(float64(n))
	}},
	{"binomial", "Separate expected successes from possible counts.", "Can the expected count be non-integral?", "For five independent trials with probability 0.4 each, the expected number is 5 × 0.4 = 2. A single outcome can still differ.", "Multiply trial count by the single-trial probability.", "successes", func(n int) (string, float64) {
		return fmt.Sprintf("In five independent trials with constant success probability %d/30, find the expected success count.", n), float64(n) / 6
	}},
	{"conditional", "Choose the conditioning population.", "A detector catches 18 faults but also flags eight good units. Are most flags true?", "Only the 26 flagged units form the denominator. 18 / 26 gives 69.23%. Counting the whole sample instead answers another question.", "Count every flagged unit exactly once.", "%", func(n int) (string, float64) {
		return fmt.Sprintf("There are 18 true flags and %d false alarms. Find the percentage of flags that are true.", n), 1800 / float64(18+n)
	}},
	{"compounding", "Distinguish compounding from simple interest.", "Does 100 growing at 8% annually exceed 140 after five years?", "Year one ends at 108. Year two earns interest on 108. After five years the balance is 100 × 1.08⁵ = 146.93.", "Apply the growth factor five times.", "currency units", func(n int) (string, float64) {
		return fmt.Sprintf("Start with 100 and compound annually for five years at %d%%. Calculate the ending balance.", n), 100 * math.Pow(1+float64(n)/100, 5)
	}},
	{"cash-flow", "Reconcile operating and free cash flow.", "Will a higher equipment purchase reduce available cash?", "Operations produce 70. Capital expenditure of 8 leaves 62. Subtracting equipment twice understates cash generation.", "Deduct capital expenditure once.", "million", func(n int) (string, float64) {
		return fmt.Sprintf("Operating cash flow is 70 million and capital expenditure is %d million. Calculate free cash flow.", n), 70 - float64(n)
	}},
}

func academyExampleFor(l LearnLesson) *academyExample {
	t := strings.ToLower(l.Title + " " + l.Section)
	for i, terms := range [][]string{{"regression", "least squares"}, {"sampling", "standard error", "central limit"}, {"binomial", "bernoulli", "probability distribution"}, {"conditional probability", "bayes", "probability"}, {"compound", "time value", "interest rate"}, {"cash flow", "cash-flow", "financial statement"}} {
		for _, term := range terms {
			if strings.Contains(t, term) {
				return &academyExamples[i]
			}
		}
	}
	return nil
}

// An explicit definition has an authored source and a verifiable retrieval
// key. Reject ambiguous terms, generated distractors and inferred synonyms.
var academyTerm = regexp.MustCompile(`(?im)^(?:\*\*)?([\pL][\pL\pN /-]{1,60}?)(?:\*\*)? *(?::|—| means | is defined as ) *([^\r\n]{12,160})$`)

func academyTerms(text string) (terms, meanings []string, anchor string) {
	counts := map[string]int{}
	var matches [][]string
	fenced := false
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if !fenced && len(line) <= 240 {
			if match := academyTerm.FindStringSubmatch(line); match != nil {
				matches = append(matches, match)
			}
		}
		if len(matches) > 256 {
			return nil, nil, ""
		}
	}
	for _, m := range matches {
		counts[strings.ToLower(strings.TrimSpace(m[1]))]++
		counts[strings.ToLower(strings.TrimSpace(m[2]))]++
	}
	for _, m := range matches {
		name, meaning := strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		key := strings.ToLower(name)
		if counts[key] != 1 || counts[strings.ToLower(meaning)] != 1 || len(m[0]) > 240 || len(name) > 64 || len(meaning) < 12 || strings.ContainsAny(meaning, "<>{}[]$") {
			continue
		}
		switch key {
		case "note", "takeaway", "lesson", "learning goal", "hint", "example", "solution", "exercise", "answer", "summary", "chapter", "worked example", "source", "definition":
			continue
		}
		if len(terms) == 0 {
			anchor = m[0]
		}
		terms, meanings = append(terms, name), append(meanings, meaning)
		if len(terms) == 5 {
			break
		}
	}
	return
}

var academyArrow = regexp.MustCompile(`\s*(?:-->|->|→)\s*`)

var academyLabel = regexp.MustCompile(`^\w+\[([^\]]+)\]$`)

func AcademyFlow(text string) ([]string, string) {
	fence := ""
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if fence == "" {
			switch line {
			case "```diagram", "```mermaid", "~~~diagram", "~~~mermaid":
				fence = line[:3]
			}
			continue
		}
		if line == fence {
			fence = ""
			continue
		}
		if len(line) > 240 || strings.ContainsAny(line, ";{}$<>") && !strings.Contains(line, "->") {
			continue
		}
		names := academyArrow.Split(line, -1)
		if len(names) < 3 || len(names) > 10 {
			continue
		}
		seen := map[string]bool{}
		for i, name := range names {
			if m := academyLabel.FindStringSubmatch(name); m != nil {
				name = m[1]
			}
			if len(name) > 64 || name == "" || seen[name] || strings.ContainsAny(name, ";[]{}$<>") {
				return nil, ""
			}
			seen[name] = true
			names[i] = name
		}
		return names, line
	}
	return nil, ""
}

func AcademyProposal(l LearnLesson) (*LearnActivity, LearnCard, LearnQuestion) {
	key := platform.Digest("learn-260/" + l.ID)[:24]
	anchor := strings.TrimSpace(l.Text)
	if len(anchor) > 180 {
		n := 180
		for n > 0 && !utf8.RuneStart(anchor[n]) {
			n--
		}
		anchor = anchor[:n]
	}
	if len(anchor) == 0 || l.Activity != nil {
		return nil, LearnCard{}, LearnQuestion{}
	}
	activity := LearnActivity{Version: 1, ID: "guided-" + key, Concept: "concept-" + key, Anchor: anchor,
		Objective:  "Explain " + l.Title + " using an example and a limit.",
		Prediction: "Before reading, write one decision that could change after this lesson.",
		Worked:     "Start with the source passage below. Identify one claim. Separate what the passage says from any extra assumption you would need to apply it.\n" + anchor,
		Hint:       "Use the lesson heading and quote one sentence of supporting evidence.",
		Retry:      "Change one condition in your example. Would the same conclusion still follow?",
		Solution:   "Self-review against the lesson. Check for an accurate claim, a source anchor, a changed assumption and a defensible consequence."}
	topic := l.Title
	if len(topic) > 200 {
		topic = "Guided application"
	}
	q := LearnQuestion{ID: "application-" + key, Lesson: l.ID, Topic: topic, Kind: "reasoning", Prompt: activity.Retry, Answers: []string{activity.Solution}, Explanation: activity.Hint}
	if m := academyExampleFor(l); m != nil {
		activity.Model = m.Model
		activity.Objective = m.Objective
		activity.Prediction = m.Prediction
		activity.Worked = m.Worked
		activity.Hint = m.Hint
		retry, answer := m.Question(15)
		activity.Retry = retry
		activity.Solution = fmt.Sprintf("%.2f %s. %s", answer, m.Unit, m.Hint)
		variant := func(n int) LearnQuestionVariant {
			question, result := m.Question(n)
			return LearnQuestionVariant{Prompt: question + " Round to two decimals.", Answers: []string{fmt.Sprintf("%.9f", result)}, Tolerance: .005001, Explanation: fmt.Sprintf("%s Result %.2f %s.", m.Hint, result, m.Unit)}
		}
		first := variant(6)
		q.Kind, q.Unit, q.Prompt, q.Answers, q.Explanation, q.Tolerance = "numeric", m.Unit, first.Prompt, first.Answers, first.Explanation, first.Tolerance
		q.Variants = []LearnQuestionVariant{variant(10), variant(12), variant(17), variant(23)}
	} else if labels, line := AcademyFlow(l.Text); len(labels) > 0 {
		activity.Anchor = line
		activity.Objective = "Reconstruct the sequence and explain the connections."
		activity.Prediction = "After " + labels[0] + ", which step comes next?"
		activity.Worked = strings.Join(labels, " → ")
		activity.Hint = "Identify the first input and final outcome before filling the middle."
		activity.Retry = "Imagine that " + labels[1] + " is missing. Explain how the next step would be affected."
		activity.Solution = "Trace the path from " + labels[0] + " through " + labels[1] + " to " + labels[2] + ". Check each link against the lesson."
		q.Kind, q.Diagram, q.Prompt = "matching", "flow", "Restore the flow diagram in the order shown in the lesson."
		q.Answers = labels
		q.Options = append(append([]string{}, labels[1:]...), labels[0])
		q.Explanation = activity.Worked
		for i := range labels {
			q.Left = append(q.Left, fmt.Sprintf("Stage %d", i+1))
		}
	} else if names, definitions, source := academyTerms(l.Text); len(names) > 0 {
		activity.Anchor = source
		activity.Objective = "Recognize the author's terminology and apply it to a new situation."
		activity.Prediction = "Which term does the author use for “" + definitions[0] + "”?"
		activity.Worked = source
		activity.Hint = "Find the defining condition in the lesson. Try to name a case that fails that condition."
		activity.Retry = "Give one example of " + names[0] + " and one near miss. Explain the difference."
		activity.Solution = "Check both examples against the author's wording. " + source
		q.Kind, q.Prompt, q.Answers, q.Explanation = "fill", activity.Prediction+" Enter the exact term.", []string{names[0]}, source
		if len(names) >= 2 {
			q.Kind, q.Prompt, q.Left = "matching", "Match the descriptions to the terms used in the lesson.", definitions
			q.Options = append(append([]string{}, names[1:]...), names[0])
			q.Answers = names
			q.Explanation = "Revisit the source definitions for " + strings.Join(names, ", ") + "."
		}
	} else {
		q.Prompt = "Using " + l.Title + ", state one claim, cite its lesson, explain a boundary and give a changed example."
	}
	card := LearnCard{ID: "recall-" + key, Lesson: l.ID, Deck: "Guided practice", Topic: topic, Front: l.Title + " · " + activity.Prediction, Back: activity.Worked, Tags: []string{"guided"}}
	return &activity, card, q
}

// The simulation asks for a decision. Only the linked numerical exercise
// has an authoritative key. The decision memo is self-reviewed.
func academyChallenge(lessons []LearnLesson, index int, x *LearnActivity, q LearnQuestion) LearnQuestion {
	l := lessons[index]
	scope := "chapter challenge"
	capstone := index == len(lessons)-1
	if capstone {
		scope = "course capstone"
	}
	link := "another claim from this lesson"
	for _, previous := range lessons[:index] {
		if capstone || previous.Section == l.Section {
			link = "the earlier lesson “" + previous.Title + "”"
			break
		}
	}
	decision, stress, criterion := "Your team wants to apply the preceding example to every future case. Decide whether to adopt, restrict or reject that rule. Give a concrete counterexample.", "Try a case that violates your most important assumption.", "explain the boundary of the claim using a counterexample"
	switch x.Model {
	case "cash-flow":
		decision = "North Quay proposes buying the business for 640 million. Its committee caps price at ten times sustainable annual free cash flow. Use your preceding answer to compute the maximum bid and the gap to the asking price. Offer, renegotiate or walk away?"
		stress = "Recalculate if maintenance spending rises by 6 million per year."
		criterion = "multiply sustainable cash flow by ten and compare with 640 million"
	case "compounding":
		decision = "A fictional museum must fund a 160-unit restoration in five years. Calculate the surplus or shortfall using the preceding balance. Can the work proceed without a new grant?"
		stress = "What if the cost rises by 15%?"
		criterion = "compare the compound balance with both cost estimates"
	case "regression":
		decision = "A plant requires a fitted improvement of at least 1.7 units per period before it funds a pilot. Compare your preceding slope with that hurdle. Explain how much confidence five readings deserve."
		stress = "Replace the last reading with 8 and fit again."
		criterion = "compare both slopes to 1.7 and discuss the influence of the final point"
	case "conditional":
		decision = "A workshop can afford to inspect every alert only if at least 60% of alerts identify genuine faults. Apply your preceding percentage. Should the team expand inspections or redesign the filter?"
		stress = "Repeat the decision with 18 true flags and 15 false alarms."
		criterion = "use all flagged units as the denominator and compare both percentages with 60%"
	case "sampling":
		decision = "A survey requires a standard error at most 3 units. Use your preceding result to decide whether to release or expand the sample. Compute the minimum independent sample size."
		stress = "Repeat the calculation for a population standard deviation of 15."
		criterion = "round the squared ratio of standard deviation to 3 up to a whole sample size"
	case "binomial":
		decision = "A workshop can handle two successes in each five-trial batch. Use the preceding expectation to recommend staffing. Could the workshop overflow even if the expected count is below two?"
		stress = "Reconsider capacity when the probability per trial is 0.6."
		criterion = "distinguish expected workload from the chance of exceeding capacity"
	}
	return LearnQuestion{
		ID: "case-" + platform.Digest("case/" + l.ID)[:24], Lesson: l.ID, After: q.ID, Kind: "case", Topic: scope,
		Prompt:      decision + " In your memo, connect “" + l.Title + "” with " + link + ". Cite each claim. " + stress,
		Answers:     []string{"Self-review · one point per criterion. State a decision. Show your evidence and " + criterion + ". Connect two cited ideas. Revisit the decision under the changed assumption."},
		Explanation: "If your evidence is incomplete, repeat the preceding exercise. For a weak link, reopen " + link + " and cite the relevant passage. For an unsupported decision, give the exact condition that would reverse it. Retry with a different constraint. This memo is self-reviewed.",
	}
}

func EnhanceAcademy(snap LearnSnapshot, selection []string, apply bool) (LearnCourse, []platform.Fields, error) {
	out := snap.Course
	out.Lessons = append([]LearnLesson(nil), out.Lessons...)
	proposed := []platform.Fields{}
	chosen := map[string]bool{}
	for _, id := range selection {
		chosen[id] = true
	}
	linked := map[string]bool{}
	for _, card := range out.Cards {
		linked[card.Lesson] = true
	}
	last := map[string]int{}
	for i, l := range out.Lessons {
		last[l.Section] = i
	}
	for i, l := range out.Lessons {
		if apply && !chosen[l.ID] {
			continue
		}
		x, card, q := AcademyProposal(l)
		if x == nil {
			continue
		}
		delete(chosen, l.ID)
		review := !linked[l.ID] && len(out.Cards) < 12000
		challenge := last[l.Section] == i
		capstone := i == len(out.Lessons)-1
		var task LearnQuestion
		if challenge {
			task = academyChallenge(out.Lessons, i, x, q)
		}
		if !apply {
			proposed = append(proposed, platform.Fields{"casePrompt": task.Prompt, "rubric": strings.Join(task.Answers, " "), "caseFeedback": task.Explanation, "lesson": l.ID, "title": l.Title, "section": l.Section, "activity": x, "review": review, "question": q.Prompt, "case": challenge, "capstone": capstone})
			continue
		}
		out.Lessons[i].Activity = x
		if review {
			out.Cards = append(out.Cards, card)
		}
		out.Questions = append(out.Questions, q)
		if challenge {
			out.Questions = append(out.Questions, task)
		}
	}
	if apply && (len(chosen) > 0 || len(selection) == 0 || len(selection) > 500) {
		return out, nil, platform.Bad("Select lessons from the latest enhancement preview")
	}
	if apply && len(out.Questions) > 500 {
		return out, nil, platform.Bad("Choose fewer lessons. This revision may contain at most 500 questions.")
	}
	return out, proposed, nil
}

func GuardUpgrade(a platform.AppRequest, id string) error {
	x, e := a.PersonalSnapshot("exam", id)
	if e != nil {
		return e
	}
	var exam LearnAttempt
	if x.Version > 0 {
		if e = json.Unmarshal(x.Data, &exam); e != nil {
			return e
		}
		if exam.Start > 0 && exam.Submitted == 0 {
			return platform.Bad("Finish your current assessment before enhancing this course")
		}
	}
	return nil
}
