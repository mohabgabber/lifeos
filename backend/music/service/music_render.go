package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
	"strconv"
	"strings"
)

func musicConvert(a platform.AppRequest, in MusicInput) (any, error) {
	if !slices.Contains(musicmodel.MusicProfiles, in.Slot) {
		return nil, platform.Bad("Choose an available bitrate")
	}
	x, err := a.Get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if x.Kind != "track" && x.Kind != "episode" {
		return nil, platform.Missing
	}
	var size int64
	err = a.Tx.QueryRowContext(a.Ctx, "SELECT total FROM lifeos_file WHERE app='music' AND item=$1 AND slot=$2 AND checksum<>''", x.ID, in.Slot).Scan(&size)
	if err == nil {
		return platform.Fields{"status": "ready", "size": size}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !x.Owned {
		return nil, platform.Forbidden
	}
	var audio musicmodel.Recording
	if err = json.Unmarshal(x.Data, &audio); err != nil {
		return nil, err
	}
	rate, _ := strconv.Atoi(in.Slot)
	if !audio.Lossless && (audio.Bitrate == 0 || audio.Bitrate <= rate) {
		return nil, platform.Bad("Keep the original when source quality is unknown or lower")
	}
	if !musicmodel.AudioEncoderAvailable() {
		return nil, platform.Problem{Code: 503, Text: "Audio conversion is unavailable. Play the original instead."}
	}
	var state string
	err = a.Tx.QueryRowContext(a.Ctx, "SELECT status FROM music_conversions WHERE item=$1 AND profile=$2", x.ID, in.Slot).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if state == "working" || state == "queued" {
		return platform.Fields{"status": state}, nil
	}
	ticket, err := a.Ticket(x.ID, "original", false)
	if err != nil {
		return nil, err
	}
	path := ticket["path"].(string)
	token := platform.Digest(path[strings.LastIndexByte(path, '/')+1:])
	_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO music_conversions(id,item,profile,status,session_key,ticket)
 VALUES($1,$2,$3,'queued',$4,$5) ON CONFLICT(item,profile) DO UPDATE SET id=$1,status='queued',session_key=$4,ticket=$5,touched=now()`, platform.RandomID(), x.ID, in.Slot, a.Session, token)
	return platform.Fields{"status": "queued"}, err
}
