package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
)

// A modern handoff is an offer. The current player and both saved queues
// survive the offer, timeout, an offline destination or autoplay refusal.
func offerMusic(a platform.AppRequest, in MusicInput, recipient string, q musicmodel.MusicQueue) (any, error) {
	var capable bool
	if err := a.Tx.QueryRowContext(a.Ctx, "SELECT relay FROM music_devices WHERE session_key=$1", recipient).Scan(&capable); err != nil {
		return nil, err
	}
	if !capable {
		return nil, platform.Problem{Code: 409, Text: "Update Music on the other device and open it there first."}
	}
	nonce := platform.RandomID()
	data, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	data, err = platform.AppSeal("music", a.ID, "move/"+nonce, data, true)
	if err != nil {
		return nil, err
	}
	_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO music_move(member,sender,receiver,nonce,item,payload) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(member) DO UPDATE SET sender=$2,receiver=$3,nonce=$4,item=$5,payload=$6,opened=false,expires=clock_timestamp()+interval '40 seconds'`, a.ID, a.Session, recipient, nonce, in.ID, data)
	return platform.Fields{"offer": nonce}, err
}

func musicRelay(a platform.AppRequest, op string, in MusicInput) (any, error) {
	if op == "remote" {
		if !slices.Contains([]string{"pause", "resume", "next", "previous", "back15", "forward15"}, in.Event) || in.ID == "" || in.Device == platform.DeviceID(a.Session) {
			return nil, platform.Bad("Choose a playback command and device")
		}
		r, e := a.Tx.ExecContext(a.Ctx, `UPDATE music_devices d SET command=$3,command_at=clock_timestamp(),command_id=$4 FROM music_player p, sessions s
 WHERE d.member=$1 AND d.device=$2 AND d.relay AND d.seen>now()-interval '20 seconds' AND p.member=d.member AND p.session_key=d.session_key AND s.digest=d.session_key AND s.expires>now()
 AND p.current_id=$4 AND p.touched>now()-interval '60 seconds' AND (d.command='' OR d.command_at<now()-interval '10 seconds')
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=d.member AND app='music') OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=d.member AND app='music' AND session_key=d.session_key AND expires>now()))`, a.ID, in.Device, in.Event, in.ID)
		if e != nil {
			return nil, e
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return nil, platform.Problem{Code: 409, Text: "Player changed or is busy. Refresh devices and try again."}
		}
		return platform.Done, nil
	}
	if in.Offer == "" {
		return nil, platform.Bad("Missing playback transfer")
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1859))", a.ID); err != nil {
		return nil, err
	}
	var item, sender string
	var payload []byte
	e := a.Tx.QueryRowContext(a.Ctx, `DELETE FROM music_move WHERE member=$1 AND receiver=$2 AND nonce=$3 AND opened AND expires>clock_timestamp() RETURNING item,sender,payload`, a.ID, a.Session, in.Offer).Scan(&item, &sender, &payload)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, platform.Problem{Code: 409, Text: "Transfer expired. Start it again on the other device."}
	}
	if e != nil {
		return nil, e
	}
	if in.Event == "decline" {
		return platform.Done, nil
	}
	if in.ID != item || in.Event != "playing" {
		return nil, platform.Forbidden
	}
	var valid bool
	e = a.Tx.QueryRowContext(a.Ctx, `SELECT EXISTS(SELECT FROM sessions s WHERE s.digest=$1 AND s.member=$2 AND s.expires>now()
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE member=$2 AND app='music') OR EXISTS(SELECT FROM lifeos_app_grant WHERE member=$2 AND app='music' AND session_key=$1 AND expires>now())))
 AND NOT EXISTS(SELECT FROM music_player WHERE member=$2 AND touched>now()-interval '60 seconds' AND (session_key<>$1 OR current_id<>$3))`, sender, a.ID, item).Scan(&valid)
	if e != nil {
		return nil, e
	}
	if !valid {
		return nil, platform.Problem{Code: 409, Text: "Playback changed while transferring."}
	}
	q, err := musicmodel.MusicOfferedQueue(a, in.Offer, payload, item)
	if err != nil {
		return nil, err
	}
	in.Confirm = true
	in.Progress.Position = q.Position
	// Use the regular claim path, including revocation of the sender's tickets.
	if _, e := musicClaim(a, platform.DeviceID(a.Session), "claim", in); e != nil {
		return nil, e
	}
	x, e := a.Personal("queue", platform.DeviceID(a.Session))
	if e != nil {
		return nil, e
	}
	_, e = a.Save(x, q)
	return platform.Done, e
}

func receiveMusicRelay(a platform.AppRequest, in MusicInput, result platform.Fields) error {
	if !in.Relay {
		return nil
	}
	// Only a client with this exact recording loaded may consume a command.
	if in.ID != "" {
		var command string
		e := a.Tx.QueryRowContext(a.Ctx, `WITH pending AS (SELECT d.session_key,d.command FROM music_devices d JOIN music_player p ON p.member=d.member AND p.session_key=d.session_key WHERE d.session_key=$1 AND d.member=$2 AND d.command_id=$3 AND p.current_id=$3 AND d.command<>'' AND d.command_at>now()-interval '10 seconds' FOR UPDATE OF d)
 UPDATE music_devices d SET command='',command_id='' FROM pending WHERE d.session_key=pending.session_key RETURNING pending.command`, a.Session, a.ID, in.ID).Scan(&command)
		if e == nil {
			result["command"] = command
		} else if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
	}
	var nonce, state string
	if in.Offer != "" {
		e := a.Tx.QueryRowContext(a.Ctx, `SELECT CASE WHEN expires>now() THEN 'pending' ELSE 'expired' END FROM music_move WHERE member=$1 AND sender=$2 AND nonce=$3`, a.ID, a.Session, in.Offer).Scan(&state)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		result["offerState"] = state
	}
	if !in.Confirm {
		return nil
	}
	var payload []byte
	var item string
	e := a.Tx.QueryRowContext(a.Ctx, `UPDATE music_move SET opened=true WHERE member=$1 AND receiver=$2 AND NOT opened AND expires>now() RETURNING nonce,item,payload`, a.ID, a.Session).Scan(&nonce, &item, &payload)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	q, e := musicmodel.MusicOfferedQueue(a, nonce, payload, item)
	if e != nil {
		return e
	}
	result["incoming"] = platform.Fields{"offer": nonce, "queue": q, "current": item, "position": q.Position, "handoff": true}
	return nil
}
