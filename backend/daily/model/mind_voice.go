package model

import (
	"lifeos/backend/internal/platform"
)

// Journal recordings are signed, little-endian PCM16 mono at 16 kHz.
// They have no container metadata, external links or file playback tickets.
const VoiceFormat = "audio/x-raw;format=S16LE;rate=16000;channels=1"

const VoiceBytesPerSecond = 32000

const maxVoiceBytes = 180 * VoiceBytesPerSecond

func ValidVoice(raw []byte) bool {
	return len(raw) >= VoiceBytesPerSecond && len(raw) <= maxVoiceBytes && len(raw)%2 == 0
}

// Keep reads inside the nested gate. Both Mind and Journal must be
// accessible for this session, including at the end of the transaction.
func JournalVoice(a platform.AppRequest, in MindInput) (any, error) {
	if a.App != platform.MindJournal || in.ID == "" {
		return nil, platform.Missing
	}
	x, err := a.Get(in.ID, false)
	if err != nil {
		return nil, err
	}
	if !x.Owned || x.Audience != "private" {
		return nil, platform.Missing
	}
	if x.Version != in.Version {
		return nil, platform.Problem{Code: 409, Text: "Reopen this entry to hear the latest recording"}
	}
	var f platform.AppFile
	err = a.Tx.QueryRowContext(a.Ctx, `SELECT id,total,checksum FROM lifeos_file
 WHERE app=$1 AND owner=$2 AND item=$3 AND slot='voice' AND checksum<>'' AND received=total AND mime=$4`, a.App, a.ID, x.ID, VoiceFormat).Scan(&f.ID, &f.Size, &f.Checksum)
	if err != nil {
		return nil, err
	}
	if f.Size < VoiceBytesPerSecond || f.Size > maxVoiceBytes {
		return nil, platform.Missing
	}
	raw, digest, err := a.ReadSealedParts(f, maxVoiceBytes)
	if err != nil {
		return nil, err
	}
	if digest != f.Checksum || !ValidVoice(raw) {
		return nil, platform.Missing
	}
	return platform.Fields{"voice": raw}, nil
}
