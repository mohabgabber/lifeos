package routing

// Merge only navigation. The names of the underlying resources, their policies,
// PINs, media and user-owned records must remain independent.
func WorkspaceID(id string) string {
	switch id {
	case "atlas":
		return "hobbies"
	case "research":
		return "learning"
	case "mesh":
		return "shield"
	default:
		return id
	}
}
