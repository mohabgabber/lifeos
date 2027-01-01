package worklab

import (
	worklabmodel "lifeos/backend/worklab/model"
	"slices"
	"testing"
	"time"
)

func TestRecruitmentCounterAndTransfer(t *testing.T) {
	p := NewCareerProfile()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, lesson := range worklabmodel.CareerLessons() {
		if lesson.Track == "deals" && lesson.Stage <= 1 {
			p.Done[lesson.ID] = 100
		}
	}
	for _, name := range []string{"Vale Partners", "Cairo Gate"} {
		v := worklabmodel.OpeningsByFirm[name]
		do := func(key string, answers []int, salary int) {
			t.Helper()
			if e := p.recruit(worklabmodel.CareerInput{Track: "deals", Employer: name, Version: p.Recruitment[name].Version, Key: key, Salary: salary, Answers: answers, Note: "Refer the discrepancy to the control team."}, now); e != nil {
				t.Fatal(e)
			}
		}
		do("apply", nil, 0)
		do("interview", []int{0}, 0)
		do("follow", []int{0, 2}, 0)
		if p.Recruitment[name].Stage != "retry" {
			t.Fatal("incorrect model passed")
		}
		do("apply", nil, 0)
		first, second := worklabmodel.InterviewNumbers(v, 2)
		do("interview", []int{first}, 0)
		do("follow", []int{second, 1}, 0)
		do("counter", nil, v.Base*110/100)
		if p.Recruitment[name].Bid != v.Base*108/100 {
			t.Fatal("counter over evidence ceiling")
		}
		do("accept", nil, p.Recruitment[name].Bid)
	}
	if p.Employer["deals"] != "Cairo Gate" || p.Recruitment["Vale Partners"].Stage != "former" || p.Done["d01"] != 100 {
		t.Fatal("transfer")
	}
}

func TestCompanyReviewRotation(t *testing.T) {
	for name := range worklabmodel.OpeningsByFirm {
		var book worklabmodel.RotationBook
		for n := 1; n <= 5; n++ {
			_, amount := worklabmodel.RotationPrompt(name, n-1, n)
			r, err := worklabmodel.RotationReview(name, book, worklabmodel.CareerInput{Answers: []int{amount, 1, n % 2, 2, 0, 1}, Note: "Retain sign-off and request independent review."}, time.Now())
			if err != nil || slices.Contains(r.Pass[:], false) || r.Stage != n-1 {
				t.Fatal(name, n, r, err)
			}
			book.Attempts = append(book.Attempts, r)
		}
		if book.Rank() != 4 {
			t.Fatal("rank not earned")
		}
	}
}
