package model

type StudyCursor struct {
	Paragraph int    `json:"paragraph,omitempty"`
	Lesson    string `json:"lesson"`
	Page      int    `json:"page"`
	Second    int    `json:"second"`
	Version   int    `json:"version"`
}
