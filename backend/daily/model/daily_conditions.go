package model

import (
	"lifeos/backend/internal/platform"
)

// Only finished runs get a server-generated parent. Manual notes, imports
// and older unversioned completions cannot act as automation inputs.
func CompletionKey(a platform.AppRequest, id, revision string) (string, error) {
	proof, e := platform.AppProof("daily", a.ID, "routine-finished", id+"\x00"+revision)
	if e != nil {
		return "", e
	}
	return platform.Digest(proof), nil
}
