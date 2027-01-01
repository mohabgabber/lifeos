package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Variants are author-supplied values and worked solutions, never executable expressions.
type LearnQuestionVariant struct {
	Prompt      string   `json:"prompt"`
	Answers     []string `json:"answers"`
	Explanation string   `json:"explanation,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
}

func (q LearnQuestion) Variant(i int) LearnQuestion {
	if i > 0 && i <= len(q.Variants) {
		v := q.Variants[i-1]
		q.Prompt, q.Answers, q.Explanation, q.Tolerance = v.Prompt, v.Answers, v.Explanation, v.Tolerance
	}
	q.Variants = nil
	return q
}

func (q LearnQuestion) Manual() bool {
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet", "chart":
		return true
	}
	return false
}

func (q LearnQuestion) Valid() bool {
	if q.Diagram != "" && (q.Diagram != "flow" || q.Kind != "matching" || len(q.Left) > 12) {
		return false
	}
	if len(q.Variants) > 24 || len(q.Variants) > 0 && q.Kind != "numeric" || math.IsNaN(q.Tolerance) || math.IsInf(q.Tolerance, 0) {
		return false
	}
	for i := range q.Variants {
		if !q.Variant(i + 1).Valid() {
			return false
		}
	}
	if !LearnText(q.Prompt, 8192) || len(q.Topic) > 250 || len(q.Explanation) > 8192 || len(q.Options) > 24 || len(q.Answers) == 0 || len(q.Answers) > 24 || len(q.Left) > 24 || q.Tolerance < 0 {
		return false
	}
	for _, a := range [][]string{q.Answers, q.Options, q.Left} {
		for _, s := range a {
			if !LearnText(s, 2048) {
				return false
			}
		}
	}
	options := map[string]bool{}
	for _, s := range q.Options {
		if options[s] && q.Kind != "chart" {
			return false
		}
		options[s] = true
	}
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet":
		return len(q.Answers) == 1
	case "chart":
		if len(q.Answers) != 1 || len(q.Options) < 2 || len(q.Left) != len(q.Options) {
			return false
		}
		for _, v := range q.Options {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
				return false
			}
		}
		return true
	case "ordering":
		if len(q.Options) < 2 || len(q.Options) != len(q.Answers) {
			return false
		}
		for _, v := range q.Answers {
			if !options[v] {
				return false
			}
			delete(options, v)
		}
		return true
	case "fill":
		return true
	case "numeric":
		n, e := strconv.ParseFloat(q.Answers[0], 64)
		return e == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && len(q.Answers) == 1
	case "truefalse", "single", "multiple", "matching":
		if len(q.Options) < 2 {
			return false
		}
		if q.Kind == "truefalse" && !slices.Equal(q.Options, []string{"True", "False"}) {
			return false
		}
		if q.Kind == "matching" && (len(q.Left) < 2 || len(q.Left) != len(q.Answers)) {
			return false
		}
		if q.Kind != "matching" && q.Kind != "multiple" && len(q.Answers) != 1 {
			return false
		}
		seen := map[string]bool{}
		for _, s := range q.Answers {
			if !options[s] || q.Kind == "multiple" && seen[s] {
				return false
			}
			seen[s] = true
		}
		return true
	}
	return false
}

func (q LearnQuestion) Grade(answer []string) float64 {
	if len(answer) == 0 {
		return 0
	}
	switch q.Kind {
	case "free", "reasoning", "case", "python", "spreadsheet", "chart":
		return 0
	case "numeric":
		n, e := strconv.ParseFloat(strings.TrimSpace(answer[0]), 64)
		key, _ := strconv.ParseFloat(q.Answers[0], 64)
		if e == nil && len(answer) == 1 && math.Abs(n-key) <= q.Tolerance {
			return 1
		}
	case "fill":
		for _, v := range q.Answers {
			if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(answer[0])) {
				return 1
			}
		}
	case "matching", "ordering":
		hit := 0
		for i, a := range q.Answers {
			if i < len(answer) && answer[i] == a {
				hit++
			}
		}
		return float64(hit) / float64(len(q.Answers))
	case "multiple":
		hit := 0
		for i, v := range answer {
			if slices.Contains(answer[:i], v) {
				continue
			}
			if slices.Contains(q.Answers, v) {
				hit++
			} else {
				hit--
			}
		}
		return float64(max(0, hit)) / float64(len(q.Answers))
	default:
		if slices.Equal(answer, q.Answers) {
			return 1
		}
	}
	return 0
}

type LearnResult struct {
	Score       float64  `json:"score"`
	Key         []string `json:"key"`
	Explanation string   `json:"explanation"`
	Self        bool     `json:"self"`
}

type LearnAttempt struct {
	Credited  map[string]bool        `json:"credited,omitempty"`
	Hints     map[string]bool        `json:"hints,omitempty"`
	Variants  map[string]int         `json:"variants,omitempty"`
	Prompts   map[string]string      `json:"prompts,omitempty"`
	Seed      int64                  `json:"seed"`
	Revision  int                    `json:"revision"`
	Order     []string               `json:"order"`
	Start     int64                  `json:"start"`
	Deadline  int64                  `json:"deadline"`
	Submitted int64                  `json:"submitted"`
	Answers   map[string][]string    `json:"answers"`
	Results   map[string]LearnResult `json:"results,omitempty"`
}

// Store prompt overrides with the private attempt so resuming on a different
// device always shows the question that will be marked. Never expose its key.
func (exam *LearnAttempt) ChooseVariants(bank map[string]LearnQuestion, prior ...LearnAttempt) {
	r := rand.New(rand.NewPCG(uint64(exam.Seed), 2))
	for _, id := range exam.Order {
		q := bank[id]
		if len(q.Variants) == 0 {
			continue
		}
		idx := r.IntN(len(q.Variants) + 1)
		if len(prior) > 0 && prior[0].Revision == exam.Revision && slices.Contains(prior[0].Order, id) && idx == prior[0].Variants[id] {
			idx = (idx + 1) % (len(q.Variants) + 1)
		}
		if idx == 0 {
			continue
		}
		if exam.Variants == nil {
			exam.Variants = map[string]int{}
			exam.Prompts = map[string]string{}
		}
		exam.Variants[id] = idx
		exam.Prompts[id] = q.Variant(idx).Prompt
	}
}

func LearnCurrent(a platform.AppRequest, id string, rev int) (platform.Fields, error) {
	x, e := a.Personal("exam", id)
	if e != nil {
		return nil, e
	}
	var exam LearnAttempt
	if x.Version != 0 {
		if e = json.Unmarshal(x.Data, &exam); e != nil {
			return nil, e
		}
		if exam.Revision != rev {
			exam = LearnAttempt{}
		}
	}
	return platform.Fields{"version": x.Version, "data": exam, "now": time.Now().UnixMilli()}, nil
}

// Place each selected question after its prerequisite chain. The package
// validator requires references to earlier items, so chains are acyclic.
func LinkedQuestions(order []string, bank map[string]LearnQuestion, limit int) []string {
	out := []string{}
	included := map[string]bool{}
	for _, key := range order {
		if len(out) >= limit {
			break
		}
		chain := []string{}
		for id := key; id != "" && !included[id]; id = bank[id].After {
			if len(chain) >= 100 || bank[id].ID == "" {
				return nil
			}
			chain = append(chain, id)
		}
		if len(out)+len(chain) > limit && (len(order) > 1 || len(out)+len(chain) > 100) {
			continue
		}
		slices.Reverse(chain)
		for _, id := range chain {
			included[id] = true
			out = append(out, id)
		}
	}
	return out
}
