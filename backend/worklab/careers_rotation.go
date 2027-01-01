package worklab

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	worklabmodel "lifeos/backend/worklab/model"
	"slices"
	"time"
)

func privateAssignment(a platform.AppRequest, in worklabmodel.CareerInput) (any, error) {
	v, ok := worklabmodel.OpeningsByFirm[in.Employer]
	if !ok || v.Track != in.Track {
		return nil, platform.Forbidden
	}
	person, err := worklabmodel.CareerRow(a, "profile", true)
	if err != nil {
		return nil, err
	}
	var p careerProfile
	if person.Version == 0 || json.Unmarshal(person.Data, &p) != nil || p.Employer[in.Track] != in.Employer {
		return nil, platform.Forbidden
	}
	x, err := worklabmodel.CareerRow(a, fmt.Sprintf("rotation%d", v.Priority), in.Key == "review")
	if err != nil {
		return nil, err
	}
	var book worklabmodel.RotationBook
	if x.Version > 0 {
		if err = json.Unmarshal(x.Data, &book); err != nil {
			return nil, err
		}
	}
	if in.Key == "review" {
		if x.Version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Reopen this assignment to review the latest packet."}
		}
		attempt, err := worklabmodel.RotationReview(in.Employer, book, in, time.Now().UTC())
		if err != nil {
			return nil, err
		}
		book.Attempts = append(book.Attempts, attempt)
		if len(book.Attempts) > 120 {
			book.Archived++
			if !slices.Contains(book.Attempts[0].Pass[:], false) {
				book.Promotions++
			}
			book.Attempts = book.Attempts[len(book.Attempts)-120:]
		}
		x, err = a.Save(x, book)
		if err != nil {
			return nil, err
		}
	}
	stage := book.Rank()
	prompt, _ := worklabmodel.RotationPrompt(in.Employer, stage, book.Archived+len(book.Attempts)+1)
	return platform.Fields{"version": x.Version, "prompt": prompt, "attempts": book.Attempts, "dimensions": worklabmodel.ReputationLabels, "rank": worklabmodel.RotationRanks[stage], "stage": stage}, nil
}
