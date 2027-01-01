package model

import (
	"lifeos/backend/internal/platform"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The same ordered catalog drives both forms, preflight and the server-side
// validator. Converters never see a free-form command or a client filesystem path.
type tbTool struct {
	Key     string    `json:"key"`
	Group   string    `json:"group"`
	Label   string    `json:"label"`
	Accept  string    `json:"accept"`
	Ext     string    `json:"ext"`
	Params  []tbParam `json:"params"`
	Combine bool      `json:"combine"`
	Preview bool      `json:"preview"`
	Runs    []string  `json:"runs"`
}

type tbParam struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Options []string `json:"options,omitempty"`
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
}

type TbStep struct {
	Op   string            `json:"op"`
	Args map[string]string `json:"args"`
}

type TbRecipe struct {
	Title   string   `json:"title"`
	Pattern string   `json:"pattern"`
	Steps   []TbStep `json:"steps"`
}

var TbTools = func() []tbTool {
	var catalog []tbTool
	group := "Documents"
	add := func(key, label, accept, ext string, params ...tbParam) {
		catalog = append(catalog, tbTool{key, group, label, accept, ext, params, slices.Contains([]string{"merge", "image_pdf", "sheet", "join", "compare", "doc_diff", "mux", "zip", "duplicates"}, key), slices.Contains([]string{"pages", "merge", "crop", "poster", "cut", "size_limit", "resize", "rotate"}, key), []string{"server"}})
		if slices.Contains([]string{"rename", "duplicates", "hash", "resize", "rotate", "crop"}, key) {
			catalog[len(catalog)-1].Runs = append(catalog[len(catalog)-1].Runs, "device")
		}
	}
	option := func(key, label, choices string) tbParam {
		opts := strings.Fields(choices)
		return tbParam{Key: key, Label: label, Value: opts[0], Options: opts}
	}
	number := func(key, label string, v, low, high int) tbParam {
		return tbParam{Key: key, Label: label, Value: strconv.Itoa(v), Min: low, Max: high}
	}
	field := func(key, label, value string) tbParam { return tbParam{Key: key, Label: label, Value: value} }
	lang := option("lang", "Text language", "eng+ara eng ara")
	degrees := option("angle", "Clockwise degrees", "90 180 270")
	quality := number("quality", "Quality (%)", 84, 10, 100)
	add("document", "Document to PDF", "docx odt txt md", "pdf", option("paper", "Layout · original or reflow", "Original A4 Letter"))
	add("doc_diff", "Compare document revisions", "docx odt txt md", "txt")
	add("tables", "Extract document tables", "docx odt", "csv")
	add("doc_text", "Document to text", "docx odt", "txt")
	group = "PDFs"
	add("image_pdf", "Images to PDF", "image", "pdf", option("paper", "Paper", "A4 Letter"))
	add("pdf_images", "PDF pages to images", "pdf", "zip", option("format", "Image format", "png jpg"))
	group = "Scans & OCR"
	add("orient", "Auto-orient scan", "image", "png")
	add("clean", "Clean & straighten scan", "image", "png", number("angle", "Fine rotation (tenths of a degree)", 0, -150, 150))
	add("ocr", "Searchable PDF", "image pdf", "pdf", lang)
	add("text", "Extract text", "pdf image", "txt", lang)
	group = "PDFs"
	add("merge", "Merge PDFs", "pdf", "pdf")
	add("pages", "Extract & reorder pages", "pdf", "pdf", field("pages", "Pages, e.g. 4,1-3,2", "1"))
	add("split", "Split into single pages", "pdf", "zip")
	add("turn", "Rotate PDF", "pdf", "pdf", degrees)
	add("repair", "Repair & rewrite PDF", "pdf", "pdf")
	add("compact", "Compress PDF", "pdf", "pdf")
	add("pdf_word", "PDF to Word · text and tables", "pdf", "docx")
	add("pdf_tables", "PDF table to CSV · detect columns", "pdf", "csv")
	add("signature", "Visible signature · typed, no certificate", "pdf", "pdf", field("text", "Signature · printed on every page", ""))
	add("size_limit", "Compress to size limit", "pdf image audio video", "limited", number("max", "Size limit", 5, 1, 98304), option("unit", "Unit", "MiB KiB MB KB"), option("quality", "Minimum quality", "Balanced High Compact"))
	add("form", "Fill text fields", "pdf", "pdf", field("values", "JSON mapping field names to text", `{}`))
	add("stamp", "Stamp each page", "pdf", "pdf", field("text", "Stamp text", "COPY"))
	add("redact", "Redact & verify flattened copy", "pdf", "pdf", field("boxes", "Page and rectangle in % from top left. One per line, e.g. 1,10,20,50,8", ""), option("frame", "Page area · full sheet or visible crop", "sheet visible"))
	add("preview", "First page preview", "pdf", "png")
	group = "Images"
	add("target", "Compress to target size", "image", "jpg", number("kb", "Maximum size (KB)", 500, 5, 98304))
	add("palette", "Extract color palette", "image", "json", number("colors", "Number of colors", 6, 2, 20))
	add("cutout", "Remove solid background", "image", "png", number("tolerance", "Edge color tolerance", 25, 0, 150))
	add("crop", "Crop", "image", "png", field("box", "Left, top, width, height (%)", "10,10,80,80"))
	add("resize", "Resize to fit", "image", "png", number("edge", "Longest edge (px)", 1440, 16, 5000))
	add("rotate", "Rotate image", "image", "png", degrees)
	add("image", "Convert image", "image", "?", option("format", "Output", "jpg png webp"), quality)
	add("thumb", "Thumbnail", "image", "jpg", number("edge", "Longest edge (px)", 320, 16, 1024))
	add("sheet", "Contact sheet", "image", "jpg", number("columns", "Columns", 4, 1, 10))
	add("strip", "Remove image metadata", "image", "png")
	group = "Audio & video"
	add("aax", "AAX to MP3", "aax", "mp3", option("bitrate", "MP3 bitrate (kbps)", "64 48 96 128"))
	add("mux", "Embed subtitles", "video srt vtt ass", "mkv")
	add("movie", "Convert video", "video", "?", option("format", "Output", "mp4 mkv webm mov"), option("scale", "Max height (px)", "1080 720 480 360"))
	media := "audio video"
	add("inspect", "Inspect codecs & tags", media, "json")
	add("cut", "Cut clip", media, "media", number("start", "Start (seconds)", 0, 0, 86400), number("duration", "Length (seconds)", 30, 1, 7200))
	add("join", "Join compatible clips", media, "media")
	add("video", "Transcode to MP4", "video", "mp4", option("scale", "Max height (px)", "720 1080 480"))
	add("audio", "Convert or extract audio", media, "?", option("format", "Format", "mp3 flac wav"), option("rate", "Sample rate (Hz)", "44100 48000 22050 16000"))
	add("normal", "Normalize volume", media, "mp3", number("level", "Integrated loudness (LUFS)", -16, -30, -8))
	add("poster", "Video still", "video", "jpg", number("start", "At (seconds)", 0, 0, 86400))
	add("subtitle", "Convert & shift subtitles", "srt vtt ass", "?", option("format", "Format", "srt vtt"), number("offset", "Shift (ms)", 0, -3600000, 3600000))
	group = "Text & data"
	add("unicode", "Normalize Unicode", "text", "txt", option("mode", "Form", "NFC NFD NFKC NFKD"))
	add("compare", "Compare two files", "text", "txt")
	add("replace", "Find & replace", "text", "txt", field("find", "Find", ""), field("replace", "Replacement", ""))
	add("lines", "Remove duplicate lines", "text", "txt")
	add("count", "Count lines, words & characters", "text", "json")
	add("json", "Validate & format JSON", "json txt", "json")
	add("xml", "Validate & format XML", "xml txt", "xml")
	add("csv", "Select columns & export", "csv txt", "?", field("columns", "Columns in order, blank for all", ""), option("format", "Format", "csv json"))
	group = "Files & privacy"
	add("rename", "Copy & rename", "*", "=")
	add("hash", "Calculate SHA-256", "*", "txt")
	add("duplicates", "Find duplicates", "*", "json")
	add("metadata", "Review image metadata", "image", "json")
	add("scrub", "Clear media tags", media, "media")
	add("zip", "Create ZIP", "*", "zip")
	add("unzip", "Extract to a clean, flat ZIP", "zip", "zip")
	group = "QR codes"
	add("qr", "Text file to QR code", "txt", "png")
	add("scan", "Read QR code", "image", "txt")
	return catalog
}()

func tbType(ext string) string {
	switch ext {
	case "png", "jpg", "jpeg", "webp", "tif", "tiff", "bmp":
		return "image"
	case "mp3", "wav", "flac", "ogg", "aac", "m4a", "opus":
		return "audio"
	case "mp4", "mkv", "avi", "mov", "webm", "m4v":
		return "video"
	case "txt", "md", "json", "csv", "tsv", "xml", "vtt", "ass", "srt", "log":
		return "text"
	}
	return ""
}

func TbFind(op string) tbTool {
	for _, t := range TbTools {
		if op == t.Key {
			return t
		}
	}
	return tbTool{}
}

func TbCheckRecipe(r *TbRecipe) error {
	r.Title = strings.TrimSpace(r.Title)
	if len(r.Title) < 1 || len(r.Title) > 100 || len(r.Pattern) > 100 || len(r.Steps) < 1 || len(r.Steps) > 8 {
		return platform.Bad("Name the recipe and choose one to eight steps")
	}
	if r.Pattern == "" {
		r.Pattern = "{name}-{n}"
	}
	if !regexp.MustCompile(`^[\p{L}\p{N} ._{}-]+$`).MatchString(r.Pattern) {
		return platform.Bad("Use a filename without folders or special characters")
	}
	grouped := false
	for i, s := range r.Steps {
		t := TbFind(s.Op)
		if t.Key == "" || t.Combine && (grouped || i > 0 && !slices.Contains([]string{"merge", "image_pdf", "sheet", "zip", "duplicates"}, t.Key)) || len(s.Args) > len(t.Params) {
			return platform.Bad("Use one combine step. Media joins, mux and comparisons must come first")
		}
		grouped = grouped || t.Combine
		if s.Args == nil {
			s.Args = map[string]string{}
			r.Steps[i].Args = s.Args
		}
		for _, p := range t.Params {
			v, ok := s.Args[p.Key]
			if !ok {
				v = p.Value
				s.Args[p.Key] = v
			}
			if len(v) > 2048 || strings.IndexByte(v, 0) >= 0 || len(p.Options) > 0 && !slices.Contains(p.Options, v) || v == "" && p.Key != "columns" && p.Key != "replace" {
				return platform.Bad("Check the options for " + t.Label)
			}
			if p.Max > 0 || p.Min < 0 {
				n, e := strconv.Atoi(v)
				if e != nil || n < p.Min || n > p.Max {
					return platform.Bad("Check the range for " + p.Label)
				}
				s.Args[p.Key] = strconv.Itoa(n)
			}
		}
		if s.Op == "size_limit" && TbTargetBytes(s) > tbLimit {
			return platform.Bad("Set a target up to 96 MiB")
		}
		if s.Op == "redact" {
			for _, row := range strings.Split(strings.TrimSpace(s.Args["boxes"]), "\n") {
				cols := strings.Split(row, ",")
				page, e := strconv.Atoi(strings.TrimSpace(cols[0]))
				if len(cols) != 5 || e != nil || page < 1 || page > 80 {
					return platform.Bad("Enter page 1–80, left, top, width and height for each rectangle")
				}
				var r [4]float64
				for i, part := range cols[1:] {
					n, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
					if err != nil || !(n >= 0 && n <= 100) {
						return platform.Bad("Use page percentages from 0 to 100")
					}
					r[i] = n
				}
				if r[2] <= 0 || r[3] <= 0 || r[0]+r[2] > 100 || r[1]+r[3] > 100 {
					return platform.Bad("Keep each rectangle inside its page")
				}
			}
			if strings.TrimSpace(s.Args["boxes"]) == "" {
				return platform.Bad("Add a redaction rectangle")
			}
		}
		if len(s.Args) != len(t.Params) {
			return platform.Bad("Unknown tool option")
		}
	}
	// The first input can vary. Require at least one supported path through
	// the whole recipe, including steps that keep the original extension.
	if len(r.Steps) > 1 {
		candidates := strings.Fields("aax png jpg jpeg webp tif tiff bmp mp3 wav flac ogg aac m4a opus mp4 mkv avi mov webm m4v txt md json csv tsv xml vtt ass srt log pdf zip odt docx bin")
		for i, step := range r.Steps {
			next := []string{}
			for _, ext := range candidates {
				if out, err := TbNext(ext, step); err == nil && !slices.Contains(next, out) {
					next = append(next, out)
				}
			}
			if len(next) == 0 {
				return platform.Bad("Step " + strconv.Itoa(i+1) + " · " + TbFind(step.Op).Label + " needs a different input format")
			}
			candidates = next
		}
	}
	return nil
}

func TbTargetBytes(step TbStep) int64 {
	n, _ := strconv.ParseInt(step.Args["max"], 10, 64)
	return n * map[string]int64{"KB": 1000, "MB": 1000000, "KiB": 1024, "MiB": 1 << 20}[step.Args["unit"]]
}

func tbCombineAt(recipe TbRecipe) int {
	for i, s := range recipe.Steps {
		if TbFind(s.Op).Combine {
			return i
		}
	}
	return -1
}

func tbExt(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

func TbNext(ext string, s TbStep) (string, error) {
	t := TbFind(s.Op)
	if t.Accept != "*" && !slices.Contains(strings.Fields(t.Accept), ext) && !slices.Contains(strings.Fields(t.Accept), tbType(ext)) {
		return "", platform.Bad(t.Label + " cannot use this file type")
	}
	switch t.Ext {
	case "=":
		return ext, nil
	case "?":
		return s.Args["format"], nil
	case "limited":
		if ext == "pdf" {
			return ext, nil
		}
		if tbType(ext) == "image" {
			return "jpg", nil
		}
		fallthrough
	case "media":
		if tbType(ext) == "video" {
			return "mp4", nil
		}
		return "mp3", nil
	}
	return t.Ext, nil
}

func TbSafe(name string) string {
	var out strings.Builder
	for _, c := range name {
		if out.Len() > 115 {
			break
		}
		if unicode.IsLetter(c) || unicode.IsNumber(c) || strings.ContainsRune(" .-_()", c) {
			out.WriteRune(c)
		} else {
			out.WriteByte('_')
		}
	}
	name = strings.Trim(out.String(), " .")
	if name == "" {
		name = "file"
	}
	if regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\.|$)`).MatchString(name) {
		name = "_" + name
	}
	return name
}
