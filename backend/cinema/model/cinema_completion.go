package model

func AllSelectedComplete(files []TransferFile, indices []int) bool {
	if len(indices) == 0 {
		return false
	}
	for _, i := range indices {
		if i < 0 || i >= len(files) || files[i].Completed != files[i].Length {
			return false
		}
	}
	return true
}
