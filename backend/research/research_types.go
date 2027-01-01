package research

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"lifeos/backend/packages"
)

// Every source belongs to a reviewed package. Storage IDs are independent of
// any identity in the package. Only this member's workspace selects live batches.
type researchManifest struct {
	packages.PackageEnvelope
	Schema   string `json:"schema"`
	Package  string `json:"package_id"`
	Revision int    `json:"revision"`
	Title    string `json:"title"`
	Locale   string `json:"locale"`
	Files    []struct {
		Path  string `json:"path"`
		SHA   string `json:"sha256"`
		Bytes int64  `json:"bytes"`
	} `json:"files"`
	Counts      map[string]int `json:"counts"`
	Preparation struct {
		Mode     string   `json:"mode"`
		Review   string   `json:"review"`
		Report   string   `json:"report"`
		Failures []string `json:"failures"`
	} `json:"preparation"`
}

type researchAuthor struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Affiliation string `json:"affiliation"`
	Identifier  string `json:"identifier"`
}

type researchStudy struct {
	Overview     string `json:"overview"`
	Technical    string `json:"technical"`
	Method       string `json:"method"`
	Sample       string `json:"sample"`
	Dates        string `json:"dates"`
	Intervention string `json:"intervention"`
	Measures     string `json:"measures"`
	Assumptions  string `json:"assumptions"`
	Results      string `json:"results"`
	Limitations  string `json:"limitations"`
	Critique     string `json:"critique"`
	Replication  string `json:"replication"`
	Questions    string `json:"questions"`
	Language     string `json:"language"`
}

type ResearchDocument struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Path        string        `json:"path"`
	Authors     []string      `json:"authors"`
	DOI         string        `json:"doi"`
	Year        int           `json:"year"`
	Publication string        `json:"publication"`
	Volume      string        `json:"volume"`
	Issue       string        `json:"issue"`
	Pages       string        `json:"pages"`
	Edition     string        `json:"edition"`
	Language    string        `json:"language"`
	Type        string        `json:"type"`
	Topics      []string      `json:"topics"`
	Labels      []string      `json:"labels"`
	Analysis    researchStudy `json:"analysis"`
}

type ResearchPassage struct {
	ID      string    `json:"id"`
	Source  string    `json:"source"`
	Page    int       `json:"page"`
	Section string    `json:"section"`
	Text    string    `json:"text"`
	OCR     bool      `json:"ocr"`
	Start   int       `json:"start"`
	End     int       `json:"end"`
	Box     []float64 `json:"box"`
}

type researchTerm struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases"`
	Simple    string   `json:"simple"`
	Technical string   `json:"technical"`
	Language  string   `json:"language"`
	Anchors   []string `json:"anchors"`
}

type ResearchClaim struct {
	ID         string   `json:"id"`
	Source     string   `json:"source"`
	Text       string   `json:"text"`
	Provenance string   `json:"provenance"`
	Language   string   `json:"language"`
	Status     string   `json:"status"`
	Rationale  string   `json:"rationale"`
	Review     string   `json:"review"`
	Terms      []string `json:"terms"`
	Anchors    []string `json:"anchors"`
}

type ResearchReference struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	Citation string `json:"citation"`
	DOI      string `json:"doi"`
}

type researchEdge struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Relation  string `json:"relation"`
	Rationale string `json:"rationale"`
}

type researchExhibit struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Anchor    string `json:"anchor"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	LaTeX     string `json:"latex"`
	Variables string `json:"variables"`
	Units     string `json:"units"`
	Example   bool   `json:"example"`
}

type ResearchPaper struct {
	Doc        ResearchDocument    `json:"document"`
	SHA        string              `json:"sha256"`
	Authors    []researchAuthor    `json:"authors"`
	Terms      []researchTerm      `json:"terms"`
	Passages   []ResearchPassage   `json:"passages"`
	Claims     []ResearchClaim     `json:"claims"`
	Exhibits   []researchExhibit   `json:"exhibits"`
	References []ResearchReference `json:"references"`
	Backlinks  []ResearchReference `json:"backlinks"`
	Edges      []researchEdge      `json:"edges"`
}

type ResearchRow struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Hash     string   `json:"hash"`
	SHA      string   `json:"sha256"`
	Pages    int      `json:"pages"`
	Warnings []string `json:"warnings"`
	Exclude  string   `json:"exclude"`
	Change   string   `json:"change"`
}

type ResearchBatch struct {
	Name     string         `json:"name"`
	Status   string         `json:"status"`
	Message  string         `json:"message"`
	File     string         `json:"file"`
	SHA      string         `json:"sha256"`
	Bytes    int64          `json:"bytes"`
	Package  string         `json:"package_id"`
	Title    string         `json:"title"`
	Revision int            `json:"revision"`
	Report   string         `json:"report"`
	Previous string         `json:"previous"`
	Rows     []ResearchRow  `json:"rows"`
	Removed  []string       `json:"removed"`
	Counts   map[string]int `json:"counts"`
}

type researchEntry struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Package string         `json:"package_id"`
	Source  string         `json:"source"`
	Anchor  string         `json:"anchor"`
	SHA     string         `json:"sha256"`
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	Changed string         `json:"changed"`
	Query   *ResearchQuery `json:"query,omitempty"`
}

type researchState struct {
	Active  map[string]string `json:"active"`
	Entries []researchEntry   `json:"entries"`
}

type ResearchQuery struct {
	Text        string `json:"text"`
	Author      string `json:"author"`
	Publication string `json:"publication"`
	DOI         string `json:"doi"`
	Title       string `json:"title"`
	Year        int    `json:"year"`
	Topic       string `json:"topic"`
	Method      string `json:"method"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	Sort        string `json:"sort"`
}

type ResearchInput struct {
	Direction   string          `json:"direction"`
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Size        int64           `json:"size"`
	Fingerprint string          `json:"fingerprint"`
	Checksum    string          `json:"checksum"`
	Version     int             `json:"version"`
	Source      string          `json:"source"`
	Query       ResearchQuery   `json:"query"`
	Entry       researchEntry   `json:"entry"`
	Entries     []researchEntry `json:"entries"`
	Offset      int             `json:"offset"`
	Style       string          `json:"style"`
	Keys        []string        `json:"keys"`
}

func ResearchLoad(a platform.AppRequest) (platform.AppItem, researchState, error) {
	x, e := a.Personal("desk", "library")
	s := researchState{Active: map[string]string{}, Entries: []researchEntry{}}
	if e == nil && x.Version > 0 {
		e = json.Unmarshal(x.Data, &s)
	}
	return x, s, e
}
