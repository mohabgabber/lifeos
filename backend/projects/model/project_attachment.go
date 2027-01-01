package model

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

type ProjectAttachment struct {
	Name, ID, Owner, Task string
}

func ProjectFileName(name string) bool {
	if strings.TrimSpace(name) != name || name == "" || len(name) > 170 || strings.ContainsAny(name, "/\\:\"*?<>|") || strings.HasPrefix(name, ".") || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) >= 0 {
		return false
	}
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp", ".pdf", ".md", ".txt", ".csv", ".docx", ".xlsx", ".pptx", ".odt"}, strings.ToLower(filepath.Ext(name)))
}
