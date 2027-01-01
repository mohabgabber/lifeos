package model

import (
	"lifeos/backend/internal/platform"
	"regexp"
)

type TransferAction struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Magnet   string `json:"magnet"`
	Metainfo string `json:"metainfo"`
	Confirm  bool   `json:"confirm"`
	Wanted   []int  `json:"wanted"`
	Download int    `json:"down"`
	Upload   int    `json:"up"`
	Begin    int    `json:"begin"`
	End      int    `json:"end"`
}

type TransferFile struct {
	Name      string `json:"name"`
	Length    int64  `json:"length"`
	Completed int64  `json:"bytesCompleted"`
}

const StageReserve = 32 << 20

var StageFull = platform.Problem{Code: 507, Text: "Torrent storage is full. Free space by erasing staged copies after import. Your Cinema library stays intact."}

type TransferJob struct {
	Outcomes       []string       `json:"outcomes,omitempty"`
	AutoClean      bool           `json:"autoClean,omitempty"`
	Selected       int            `json:"selected,omitempty"`
	RetryIn        int            `json:"retryIn,omitempty"`
	StageAvailable *int64         `json:"stageAvailable"`
	StageFull      bool           `json:"stageFull"`
	Peers          int            `json:"peersConnected"`
	ID             string         `json:"hashString"`
	Name           string         `json:"name"`
	Labels         []string       `json:"labels,omitempty"`
	Dir            string         `json:"downloadDir,omitempty"`
	Status         int            `json:"status"`
	Error          int            `json:"error"`
	Files          []TransferFile `json:"files"`
	Wanted         []int          `json:"wanted"`
	Position       int            `json:"queuePosition"`
	Down           int            `json:"rateDownload"`
	Up             int            `json:"rateUpload"`
	Percent        float64        `json:"percentDone"`
	Metadata       float64        `json:"metadataPercentComplete"`
	DownLimited    bool           `json:"downloadLimited"`
	UpLimited      bool           `json:"uploadLimited"`
	DownLimit      int            `json:"downloadLimit"`
	UpLimit        int            `json:"uploadLimit"`
	Remaining      int64          `json:"leftUntilDone"`
	Unchecked      int64          `json:"haveUnchecked"`
	Verified       int64          `json:"haveValid"`
	Ready          bool           `json:"ready"`
	ImportSource   string         `json:"-"`
	Collection     string         `json:"collection,omitempty"`
	Phase          string         `json:"phase,omitempty"`
	Imported       int            `json:"imported,omitempty"`
	Skipped        int            `json:"skipped,omitempty"`
}

type TransferArgs = map[string]any

var TransferUnavailable = platform.Problem{Code: 503, Text: "Transfer service unavailable. Check its dedicated instance and staging area."}

var TransferHash = regexp.MustCompile("^[a-fA-F0-9]{40}$")

var MagnetHash = regexp.MustCompile("(?i)^urn:btih:([a-f0-9]{40}|[a-z2-7]{32})$")

const StagedPrefix = "Verified transfer · "

// Transmission reserves files in advance. Remaining payload can legitimately
// exceed filesystem free space for an already allocated transfer.
func (j TransferJob) BlockedByStage(free int64) bool {
	return free < StageReserve && !j.Ready && (j.Error != 0 || j.Metadata < 1 || (free == 0 && j.Down == 0 && j.Remaining > 0))
}
