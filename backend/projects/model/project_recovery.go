package model

// Store only the deleted work item. Children and files remain live and can be
// edited while the parent is in the bin. Never roll back a whole project.
type RemovedWork struct {
	Item         ProjectTask
	Index        int
	Children     []string
	Dependencies []string
	Files        []string
	Focus        []ProjectFocus
	Events       []ProjectEvent
}
