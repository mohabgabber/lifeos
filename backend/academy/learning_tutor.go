package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"net/http"
)

func courseTutor(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in academymodel.TutorRequest
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if !in.Cloud {
		return nil, platform.Bad("Choose Ask AI to share excerpts")
	}
	item, e := a.Get(in.ID, false)
	if e != nil {
		return nil, e
	}
	if item.Kind != "course" || !item.Owned {
		return nil, platform.Missing
	}
	var head academymodel.LearnHeader
	if e = json.Unmarshal(item.Data, &head); e != nil {
		return nil, e
	}
	snap, e := academymodel.LearnVersion(a, head.Snapshot)
	if e != nil {
		return nil, e
	}
	var p academymodel.LearnProgress
	progress, e := a.Personal("progress", item.ID)
	if e != nil {
		return nil, e
	}
	if progress.Version > 0 {
		if e = json.Unmarshal(progress.Data, &p); e != nil {
			return nil, e
		}
	}
	instruction, prompt, e := academymodel.TutorPrompt(in, snap.Course, p)
	if e != nil {
		return nil, e
	}
	if in.Context {
		info, err := academymodel.AcademyEvidence(a, item, snap.Course)
		if err != nil {
			return nil, err
		}
		if f := info.(platform.Fields)["lessons"].(map[string]*academymodel.StudyEvidence)[in.Lesson]; f != nil {
			hints, _ := json.Marshal(platform.Fields{"stage": f.Stage, "incorrect": f.Graded - f.Correct, "cardLapses": f.Lapses, "delayedSuccesses": f.Recalled})
			prompt += "\nAggregate learner context " + string(hints)
			instruction += " Adapt the complexity to the stage. If previous errors occurred, add one retrieval prompt and give a hint first."
		}
	}
	answer, mode := "", "local"
	if dailymodel.CoachConfigured() {
		answer, mode = dailyrecords.CoachCompletion(s, a, item.ID, instruction, prompt, "", false)
	}
	return platform.Fields{"answer": answer, "mode": mode}, nil
}
