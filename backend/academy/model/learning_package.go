package model

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"unicode/utf8"
)

type LearnUpload struct {
	Name   string      `json:"name"`
	Header LearnHeader `json:"header"`
	Status string      `json:"status"`
}

type LearnBundle struct {
	Merge   bool
	Reviews []ReviewEvent
	Course  LearnCourse
	Mimes   map[string]string
	Files   map[string][]byte
}

func StrictData(data []byte, v any) bool {
	if !utf8.Valid(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

var CoursePath = regexp.MustCompile(`^assets/[a-zA-Z0-9_-]{1,64}\.[a-zA-Z0-9]{1,8}$`)
