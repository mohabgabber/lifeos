package worklab

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	worklabmodel "lifeos/backend/worklab/model"
)

func careerBank(a platform.AppRequest, in worklabmodel.CareerInput) (any, error) {
	if in.Key == "rotation" || in.Key == "review" {
		return privateAssignment(a, in)
	}
	write := in.Key != ""
	x, err := worklabmodel.CareerRow(a, "mandates", write)
	if err != nil {
		return nil, err
	}
	var s worklabmodel.BankState
	if x.Version > 0 {
		if err = json.Unmarshal(x.Data, &s); err != nil {
			return nil, err
		}
	}
	if write {
		if in.Version != x.Version {
			return nil, platform.Problem{Code: 409, Text: "The desk changed on another device. Refresh to review it."}
		}
		if err = s.Act(in); err != nil {
			return nil, err
		}
		x, err = a.Save(x, s)
		if err != nil {
			return nil, err
		}
	}
	return s.Snapshot(x.Version), nil
}
