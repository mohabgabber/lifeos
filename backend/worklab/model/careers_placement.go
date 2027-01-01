package model

import (
	"time"
)

type CareerApplication struct {
	Stage                                                         string
	Attempt, Version, Model, Follow, Conduct, Bid, Ceiling, Score int
	Reason, Response                                              string
}

type CareerAppointment struct {
	Track, Firm, From, Event, Reason string
	Annual, Score                    int
	At                               time.Time
}

type careerVacancy struct {
	Track          string `json:"-"`
	Base, Priority int    `json:"-"`
}

var OpeningsByFirm = map[string]careerVacancy{
	"Aster Peak": {"quant", 85000, 0}, "Delta Arc": {"quant", 90000, 1}, "Cairo Gate": {"deals", 75000, 2}, "Vale Partners": {"deals", 80000, 3},
}

func InterviewNumbers(v careerVacancy, n int) (int, int) {
	units := 10 + v.Priority*2 + n%13
	move := 6 + n%5
	if v.Track == "quant" {
		return units * (move - 2), units * (move - 5)
	}
	return units * move, units * move / 2
}
