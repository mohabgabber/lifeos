package daily

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	projectspkg "lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
)

// A collaborative project contributes only tasks assigned to this member.
// Unassigned tasks count only in the current member's own projects.
func lifeProjectHistory(a platform.AppRequest, visit func(platform.AppItem, projectsmodel.ProjectTask) error) error {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='project' AND (i.owner=$2 OR i.audience='collaborative')", a.App, a.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.ReadItem(rows)
		if err != nil {
			return err
		}
		p := projectspkg.ProjectRecord{X: x}
		if err = json.Unmarshal(x.Data, &p.ProjectData); err != nil {
			return err
		}

		for _, t := range p.Tasks {
			if !lifeTaskVisible(p, t, a.ID) {
				continue
			}
			if err = visit(x, t); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

func lifeTaskVisible(p projectspkg.ProjectRecord, t projectsmodel.ProjectTask, member string) bool {
	return p.Role(member) != "" && t.Stage == "Done" && len(t.Completed) >= 10 && (t.Assignee == member || t.Assignee == "" && p.X.Owner == member)
}
