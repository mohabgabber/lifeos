package main

// Journal recordings are signed, little-endian PCM16 mono at 16 kHz.
// They have no container metadata, external links or file playback tickets.
const voiceFormat = "audio/x-raw;format=S16LE;rate=16000;channels=1"
const voiceBytesPerSecond = 32000
const maxVoiceBytes = 180 * voiceBytesPerSecond

func validVoice(raw []byte) bool {
	return len(raw) >= voiceBytesPerSecond && len(raw) <= maxVoiceBytes && len(raw)%2 == 0
}

// Keep reads inside the nested gate. Both Mind and Journal must be
// accessible for this session, including at the end of the transaction.
func (a appRequest) journalVoice(in mindInput) (any, error) {
	if a.App != mindJournal || in.ID == "" {
		return nil, missing
	}
	x, err := a.get(in.ID, false)
	if err != nil {
		return nil, err
	}
	if !x.Owned || x.Audience != "private" {
		return nil, missing
	}
	if x.Version != in.Version {
		return nil, problem{409, "Reopen this entry to hear the latest recording"}
	}
	var f appFile
	err = a.tx.QueryRowContext(a.ctx, `SELECT id,total,checksum FROM lifeos_file
 WHERE app=$1 AND owner=$2 AND item=$3 AND slot='voice' AND checksum<>'' AND received=total AND mime=$4`, a.App, a.ID, x.ID, voiceFormat).Scan(&f.ID, &f.Size, &f.Checksum)
	if err != nil {
		return nil, err
	}
	if f.Size < voiceBytesPerSecond || f.Size > maxVoiceBytes {
		return nil, missing
	}
	raw, digest, err := a.readSealedParts(f, maxVoiceBytes)
	if err != nil {
		return nil, err
	}
	if digest != f.Checksum || !validVoice(raw) {
		return nil, missing
	}
	return fields{"voice": raw}, nil
}
